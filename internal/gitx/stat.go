package gitx

import (
	"os"
)

func lookStat(path string) (os.FileInfo, error) {
	return os.Stat(path)
}
