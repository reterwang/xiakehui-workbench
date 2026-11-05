package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// WikiReviewRepository uses the existing revision ledger for proposals and
// review decisions; wiki_pages remains the published projection.
type WikiReviewRepository interface {
	SubmitWikiRevision(context.Context, *types.WikiPage, *types.WikiPage) (*types.WikiPage, error)
	ReviewWikiRevision(context.Context, string, types.WikiReviewRequest, string) (*types.WikiPage, error)
	ListWikiChanges(context.Context, string, string, int, int) (*types.WikiChangeList, error)
	GetWikiDraft(context.Context, *types.WikiPage) (*types.WikiPage, error)
}

type WikiReviewService interface {
	ListWikiChanges(context.Context, string, string, int, int) (*types.WikiChangeList, error)
	ReviewWikiRevision(context.Context, string, types.WikiReviewRequest) (*types.WikiPage, error)
}

type WikiEditingService interface {
	GetWikiEditingPage(context.Context, string, string) (*types.WikiPage, error)
}
