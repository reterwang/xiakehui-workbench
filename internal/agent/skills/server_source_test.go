package skills

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestServerSkillStagesSharedArchiveAndRechecksAuthorization(t *testing.T) {
	archive := zipArchive(t, map[string]string{"SKILL.md": "---\nname: server\ndescription: example\n---\nRead server resources", "scripts/run.py": "print('ok')"})
	row := &types.TenantSkillEntity{Name: "server--id", ServerStored: true, Enabled: true, Status: types.SkillStatusReady, Instructions: "instructions", BundleRef: "zip"}
	source := NewTenantSkillSource([]*types.TenantSkillEntity{row}, func(*types.TenantSkillEntity) ([]byte, error) { return archive, nil })
	allowed := true
	source.Authorize = func(*types.TenantSkillEntity) error {
		if !allowed {
			return errors.New("revoked")
		}
		return nil
	}
	store := &stagingStore{files: map[string][]byte{}}
	manager := NewManager(&ManagerConfig{Enabled: true}, &stagingManager{store: store}).WithTenantSource(&ServerSource{SkillSource: source})
	require.NoError(t, manager.Initialize(context.Background()))
	_, image := manager.SandboxSkillDir(row.Name)
	require.False(t, image)
	_, env, err := manager.PrepareShellEnvironment(context.Background(), "session", row.Name, "python3 scripts/run.py", nil)
	require.NoError(t, err)
	require.NotEmpty(t, env[skillDirEnvVar])
	require.NotZero(t, store.writes)
	writes := store.writes
	_, _, err = manager.PrepareShellEnvironment(context.Background(), "session", row.Name, "true", nil)
	require.NoError(t, err)
	require.Equal(t, writes, store.writes)
	allowed = false
	_, _, err = manager.PrepareShellEnvironment(context.Background(), "session", row.Name, "true", nil)
	require.Error(t, err)
	_, err = manager.LoadSkill(context.Background(), row.Name)
	require.Error(t, err)
}

func TestServerSkillDependencyFailureBlocksExecutionAndRetries(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"test"}`), 0600))
	bin := t.TempDir()
	npm := filepath.Join(bin, "npm")
	require.NoError(t, os.WriteFile(npm, []byte("#!/bin/sh\nexit 1\n"), 0700))
	run := func() error {
		c := exec.Command("bash", "-c", serverDependencySetup(dir)+"touch "+filepath.Join(dir, "executed"))
		c.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		return c.Run()
	}
	require.Error(t, run())
	_, err := os.Stat(filepath.Join(dir, "executed"))
	require.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(dir, ".weknora-deps-ready"))
	require.True(t, os.IsNotExist(err))
	require.NoError(t, os.WriteFile(npm, []byte("#!/bin/sh\nexit 0\n"), 0700))
	require.NoError(t, run())
	_, err = os.Stat(filepath.Join(dir, "executed"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(npm, []byte("#!/bin/sh\nexit 1\n"), 0700))
	require.NoError(t, run(), "successful dependency preparation is reused")
}
