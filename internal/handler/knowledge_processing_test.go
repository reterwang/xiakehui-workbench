package handler

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKnowledgeProcessingSyncErrorDoesNotExposeCredentials(t *testing.T) {
	require.Equal(t, "", processingSyncError(""))
	message := processingSyncError("upstream rejected Bearer private-secret-token")
	require.NotContains(t, message, "private-secret-token")
	require.Contains(t, message, "同步日志")
}
