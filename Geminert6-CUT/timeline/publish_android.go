//go:build android && (amd64 || arm64)

package timeline

import "os"

func publishGeneration(j *Journal, temp, dest string, stageID os.FileInfo, b []byte) (bool, error) {
	return publishRenameGeneration(j, temp, dest, stageID, b)
}
func cleanupGeneration(j *Journal, temp string, stageID os.FileInfo) {
	cleanupRenameGeneration(j, temp, stageID)
}
