// Package documentassetops implements bounded operator previews and repairs.
// It never starts workers, calls a model, or changes source content/files.
package documentassetops

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	filesvc "github.com/Tencent/WeKnora/internal/application/service/file"
	"github.com/Tencent/WeKnora/internal/documentassets"
	"github.com/Tencent/WeKnora/internal/storageurl"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type plan struct {
	Tenant  uint64                 `json:"tenant_id"`
	KB      string                 `json:"knowledge_base_id"`
	Request documentassets.Request `json:"request"`
	Report  *documentassets.Report `json:"report"`
}

// Run uses the application's configured database and storage, without running a server.
func Run() error {
	tenant := flag.Uint64("tenant-id", 0, "exact knowledge base owner")
	kb := flag.String("kb-id", "", "exact knowledge base ID")
	cursor := flag.String("cursor", "", "document cursor from previous preview")
	limit := flag.Int("limit", 20, "documents per page, at most 50")
	ids := flag.String("document-ids", "", "comma-separated main document IDs")
	output := flag.String("out", "", "new private report file, required")
	apply := flag.String("apply", "", "previous preview file; recheck token before applying")
	clean := flag.Bool("clean-structure", false, "confirm one-main-document directory contract")
	flag.Parse()
	if *output == "" {
		return fmt.Errorf("--out is required")
	}
	file, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	saved := plan{
		Tenant: *tenant,
		KB:     *kb, Request: documentassets.Request{Cursor: *cursor, Limit: *limit, CleanStructure: *clean},
	}
	if *ids != "" {
		saved.Request.DocumentIDs = strings.Split(*ids, ",")
	}
	mode := "preview"
	if *apply != "" {
		data, readErr := os.ReadFile(*apply)
		if readErr != nil {
			return readErr
		}
		if err = json.Unmarshal(data, &saved); err != nil {
			return err
		}
		mode = "apply"
	}
	if saved.Tenant == 0 || saved.KB == "" {
		return fmt.Errorf("exact tenant and KB required")
	}
	driver := os.Getenv("DB_DRIVER")
	if driver != "" && driver != "postgres" {
		return fmt.Errorf("operator command requires PostgreSQL; use the guarded preview/apply API for Lite")
	}
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	user := os.Getenv("DB_USER")
	if user == "" {
		user = "postgres"
	}
	u := url.URL{
		Scheme: "postgres",
		Host: net.JoinHostPort(os.Getenv("DB_HOST"),
			port), Path: "/" + os.Getenv("DB_NAME"), User: url.UserPassword(user, os.Getenv("DB_PASSWORD")),
	}
	q := url.Values{}
	ssl := os.Getenv("DB_SSLMODE")
	if ssl == "" {
		ssl = "disable"
	}
	q.Set("sslmode", ssl)
	u.RawQuery = q.Encode()
	db,
		err := gorm.Open(postgres.Open(u.String()),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		return fmt.Errorf("open configured database failed")
	}
	connection, err := db.DB()
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }()
	connection.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if !db.Migrator().HasTable(&types.DocumentAsset{}) {
		return fmt.Errorf("document asset migration required first")
	}
	var owner types.Tenant
	var base types.KnowledgeBase
	if err = db.WithContext(ctx).First(&owner, "id = ?", saved.Tenant).Error; err != nil {
		return fmt.Errorf("owner not found")
	}
	if err = db.WithContext(ctx).First(&base, "id = ? AND tenant_id = ?", saved.KB, saved.Tenant).Error; err != nil {
		return fmt.Errorf("KB not found in exact tenant")
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, owner.ID)
	ctx = context.WithValue(ctx, types.TenantInfoContextKey, &owner)
	catalog := service.NewResourceCatalog(repository.NewResourceRepository(db))
	storage := service.NewStorageBackendServiceWithResources(repository.NewStorageBackendRepository(db), db, catalog)
	files := filesvc.NewResourceCatalogFileService(filesvc.NewLocalFileService(storageurl.LocalStorageBaseDir(),
		""), catalog)
	assets := documentassets.NewService(db, catalog, files, storage)
	if mode == "apply" {
		if saved.Report == nil {
			return fmt.Errorf("preview report missing")
		}
		saved.Report, err = assets.Apply(ctx, saved.Tenant, saved.KB, saved.Request, saved.Report.Token)
	} else {
		saved.Report, err = assets.Preview(ctx, saved.Tenant, saved.KB, saved.Request)
	}
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		return err
	}
	fmt.Printf("%s %s next_cursor=%s\n", mode, saved.Report.String(), saved.Report.NextCursor)
	return nil
}
