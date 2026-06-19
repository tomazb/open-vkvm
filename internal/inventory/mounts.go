package inventory

import (
	"bufio"
	"io"
	"strings"
)

func ParseMountInfo(r io.Reader) (map[string]string, error) {
	mounts := map[string]string{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if separator < 0 || separator+2 >= len(fields) || len(fields) < 5 {
			continue
		}
		mountpoint := fields[4]
		source := fields[separator+2]
		if strings.HasPrefix(source, "/dev/") {
			mounts[source] = mountpoint
		}
	}
	return mounts, scanner.Err()
}
