package rerank

import (
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/api"
)

const (
	// rerankSpecialTokenReserve reserves tokens for cross-encoder special tokens
	// (e.g. XLM-R's <s> query </s></s> passage </s>) and small framing overhead.
	rerankSpecialTokenReserve = 16
)

var (
	// reMaxContextTokens matches upstream context-length errors such as:
	// - "This model's maximum context length is 512 tokens."
	// - "Input validation error: inputs must have less than 512 tokens."
	// - "maximum input length is 512 tokens"
	reMaxContextTokens = regexp.MustCompile(
		`(?i)(?:maximum context length is|must have less than|max(?:imum)?(?: input| sequence)? length(?:\s+is|\s+of)?)\s+(\d+)\s+tokens`,
	)
	// reRequestedTokens extracts the requested token count when reported alongside
	// the maximum context length, e.g. "you requested 515 tokens", "resulted in 525 tokens",
	// or "Given: 540".
	reRequestedTokens = regexp.MustCompile(
		`(?i)(?:(?:requested|resulted in|got)\s+(\d+)\s+tokens|given:\s*(\d+))`,
	)
)

// knownShortContextRerankModels lists well-known cross-encoder rerankers whose
// backbone enforces a 512-token per-(query, passage) context limit.
// Larger-context models like bge-reranker-v2-m3 (8192) are intentionally excluded.
var knownShortContextRerankModels = map[string]int{
	"bge-reranker-base":  512,
	"bge-reranker-large": 512,
	"bce-reranker-base":  512,
}

// resolveContextTokens determines the per-(query, passage) token context limit
// for client-side pre-trimming. Returns 0 when no token-based pre-trimming
// should be applied (e.g. server-side truncation is already enabled, or the
// model has no known short context window).
func resolveContextTokens(
	modelName, remoteModel string,
	specWindow int,
	settings api.RerankSettings,
	rerankAPI api.RerankAPI,
) int {
	if hasServerSideTruncation(settings, rerankAPI) {
		return 0
	}
	if specWindow > 0 {
		return specWindow
	}
	// Vendors that already declare explicit character ceilings (e.g. Qianfan,
	// Zhipu, LKEAP) keep their documented limits unless overridden via Spec.
	if settings.MaxDocumentChars > 0 || settings.MaxRequestChars > 0 {
		return 0
	}
	return knownRerankContextTokens(modelName, remoteModel)
}

func hasServerSideTruncation(settings api.RerankSettings, rerankAPI api.RerankAPI) bool {
	if settings.Truncate != "" {
		return true
	}
	if settings.AcceptsTruncatePromptTokens && settings.TruncatePromptTokens > 0 {
		return true
	}
	return rerankAPI == api.RerankTEI
}

// knownRerankContextTokens returns the documented per-pair token limit for
// known short-context cross-encoder models, matching optional org prefixes
// (e.g. "BAAI/bge-reranker-base") and variant suffixes (e.g. "-fp16", "_v1", ":latest").
func knownRerankContextTokens(names ...string) int {
	for _, raw := range names {
		base := normalizeModelBasename(raw)
		if base == "" {
			continue
		}
		for prefix, limit := range knownShortContextRerankModels {
			if matchesModelFamily(base, prefix) {
				return limit
			}
		}
	}
	return 0
}

func normalizeModelBasename(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.TrimSpace(s)
}

func matchesModelFamily(name, family string) bool {
	if name == family {
		return true
	}
	if !strings.HasPrefix(name, family) || len(name) <= len(family) {
		return false
	}
	switch name[len(family)] {
	case '-', '_', ':', '@', '.':
		return true
	default:
		return false
	}
}

func tokenReserve(maxTokens int) int {
	if maxTokens <= 0 {
		return 0
	}
	reserve := rerankSpecialTokenReserve
	if quarter := max(maxTokens/4, 4); quarter < reserve {
		reserve = quarter
	}
	if reserve >= maxTokens {
		return max(maxTokens-1, 0)
	}
	return reserve
}

// estimateTokensConservative estimates the token count of text conservatively
// for SentencePiece / BERT tokenizers (such as XLM-RoBERTa used by bge-reranker)
// without pulling in a tokenizer dependency.
func estimateTokensConservative(text string) int {
	var total float64
	for _, r := range text {
		switch {
		case unicode.IsSpace(r):
			total += 0.25
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			total += 0.50
		case r >= '0' && r <= '9':
			total += 0.80
		case r < utf8.RuneSelf:
			total += 1.00
		default:
			total += 1.20
		}
	}
	return int(math.Ceil(total))
}

// MaxQueryRunesForTokens returns a safe rune ceiling for a query under a
// per-pair token context window, capping the query at half the usable budget
// so passages always retain room for relevance scoring.
func MaxQueryRunesForTokens(maxTokens int) int {
	if maxTokens <= 0 {
		return 0
	}
	budget := max(maxTokens-tokenReserve(maxTokens), 1)
	queryTokens := max(budget/2, 1)
	return max(queryTokens*3/4, 1)
}

// MaxPassageRunesForTokens returns a safe rune ceiling for each passage paired
// with query under a per-pair token context window.
func MaxPassageRunesForTokens(maxTokens int, query string) int {
	if maxTokens <= 0 {
		return 0
	}
	budget := max(maxTokens-tokenReserve(maxTokens), 1)
	remaining := budget - estimateTokensConservative(query)
	if remaining <= 0 {
		return 1
	}
	return max(remaining*3/4, 1)
}

// ParseContextLengthError detects an upstream 400/422 error indicating that a
// rerank input exceeded the model's maximum context length, returning the
// reported maximum token limit and (when available) the requested token count.
func ParseContextLengthError(err error) (maxTokens int, requestedTokens int, ok bool) {
	if err == nil {
		return 0, 0, false
	}
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) &&
		httpErr.StatusCode != http.StatusBadRequest &&
		httpErr.StatusCode != http.StatusUnprocessableEntity {
		return 0, 0, false
	}

	msg := err.Error()
	m := reMaxContextTokens.FindStringSubmatch(msg)
	if len(m) < 2 {
		return 0, 0, false
	}
	maxVal, parseErr := strconv.Atoi(m[1])
	if parseErr != nil || maxVal <= 0 {
		return 0, 0, false
	}

	if rm := reRequestedTokens.FindStringSubmatch(msg); len(rm) >= 3 {
		raw := rm[1]
		if raw == "" {
			raw = rm[2]
		}
		if reqVal, err := strconv.Atoi(raw); err == nil && reqVal > 0 {
			requestedTokens = reqVal
		}
	}
	return maxVal, requestedTokens, true
}

// ShrinkRunesForContextRetry computes a tighter rune limit when an input still
// exceeded maxTokens despite fitting within the initial estimate.
func ShrinkRunesForContextRetry(currentMaxRunes, maxTokens, requestedTokens int) int {
	if currentMaxRunes <= 1 {
		return currentMaxRunes
	}
	var shrunk int
	if requestedTokens > maxTokens && maxTokens > 0 {
		target := float64(max(maxTokens-tokenReserve(maxTokens), 1)) * 0.85
		shrunk = int(float64(currentMaxRunes) * target / float64(requestedTokens))
	} else {
		shrunk = currentMaxRunes * 65 / 100
	}
	if shrunk >= currentMaxRunes {
		shrunk = currentMaxRunes - 1
	}
	return max(shrunk, 1)
}
