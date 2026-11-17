package skills

import "github.com/Tencent/WeKnora/internal/sandbox"

// ServerSource deliberately exposes only SkillSource: scripts are staged in
// the caller's session instead of executing from the shared sandbox image.
type ServerSource struct{ SkillSource }

// The immutable staged directory scopes dependencies to this resource version
// and session. The ready marker is written only after both installers succeed.
func serverDependencySetup(dir string) string {
	d := sandbox.ShellQuote(dir)
	return "if [ ! -f " + d + "/.weknora-deps-ready ]; then " +
		"if [ -f " + d + "/requirements.txt ]; then " +
		"if command -v uv >/dev/null 2>&1; then uv venv " + d + "/.venv && uv pip install --python " + d + "/.venv/bin/python -r " + d + "/requirements.txt; " +
		"else python3 -m venv " + d + "/.venv && " + d + "/.venv/bin/python -m pip install -r " + d + "/requirements.txt; fi || exit 1; fi; " +
		"if [ -f " + d + "/package.json ]; then (cd " + d + " && if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi) || exit 1; fi; " +
		"touch " + d + "/.weknora-deps-ready || exit 1; fi; "
}
