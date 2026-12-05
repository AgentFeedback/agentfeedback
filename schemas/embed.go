// docs/implementation-rules/schemas.md#package-role
package schemas

import "embed"

//go:embed envelope.v1.json kinds/*.json checkup-report.v1.json
var FS embed.FS
