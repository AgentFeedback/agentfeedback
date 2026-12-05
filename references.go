// docs/implementation-rules/root.md#embedded-reference-files
package agentfeedback

import "embed"

// docs/implementation-rules/root.md#embedded-reference-files
//
//go:embed AGENT-INSTALL*.md docs/*.md docs/recipes/*.md docs/integrations/*.md docs/openapi.yaml schemas/*.json schemas/kinds/*.json
var References embed.FS

//go:embed skills/agentfeedback/scripts/install.sh
var InstallScript []byte

//go:embed skills/agentfeedback-triage
var Triage embed.FS
