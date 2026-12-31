//go:build android && !(amd64 || arm64)

package timeline

import "os"

func publishGeneration(j *Journal, temp, dest string, stageID os.FileInfo, b []byte) (bool, error) {
	return false, bad("native no-replace publication unsupported on this Android ABI")
}
func cleanupGeneration(j *Journal, temp string, stageID os.FileInfo) {
	if stageID == nil || j.checkRoot() != nil {
		return
	}
	if info, e := os.Lstat(temp); e == nil && info.Mode().IsRegular() && os.SameFile(info, stageID) {
		_ = os.Remove(temp)
	}
}
