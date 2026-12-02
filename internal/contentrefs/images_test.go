package contentrefs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeNativeFeishuAndHTMLWithoutReplacingProseOrPrefixes(t *testing.T) {
	input := `token1 ![](token1) ![x](token10) <img scale="1" src="token1"/> [download](token1)`
	out := RewriteImages(input, map[string]string{"token1": "resource://stored"})
	require.Equal(t,
		`token1 ![](resource://stored) ![x](token10) <img scale="1" src="resource://stored"/> [download](token1)`,
		out)
	require.Equal(t, []string{"resource://stored", "token10", "token1"}, References(out))
}

func TestCodeExamplesNeverCreateOrRewriteImageReferences(t *testing.T) {
	input := "`![](example.png)`\n```md\n![](example.png)\n```\n![](real.png)"
	require.Equal(t, []string{"real.png"}, References(input))
	out := RewriteImages(input, map[string]string{"example.png": "wrong", "real.png": "stored"})
	require.NotContains(t, out, "wrong")
	require.Contains(t, out, "![](stored)")
}
