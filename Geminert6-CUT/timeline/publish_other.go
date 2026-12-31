//go:build !android

package timeline

import (
	"fmt"
	"os"
)

func publishGeneration(j *Journal, temp, dest string, stageID os.FileInfo, b []byte) (bool, error) {
	if e := os.Link(temp, dest); e != nil {
		return false, fmt.Errorf("new generation was not published (no existing file replaced): %w", e)
	}
	return true, nil
}
func cleanupGeneration(j *Journal, temp string, stageID os.FileInfo) { _ = os.Remove(temp) }
