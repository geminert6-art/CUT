package timeline2

import (
	"fmt"
	"regexp"
)

var commitV2 = regexp.MustCompile(`^cut-v2-[0-9]{8}\.json$`)
var stageV2 = regexp.MustCompile(`^\.cut-v2-stage-[0-9a-f-]{36}$`)

func journalName(n int) string { return fmt.Sprintf("cut-v2-%08d.json", n) }
func isV2Stage(name string) bool {
	return stageV2.MatchString(name) && uuid.MatchString(name[len(".cut-v2-stage-"):])
}
