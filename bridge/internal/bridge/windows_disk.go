package bridge

import "strings"

type diskThroughput struct {
	read, write metricValue
}

func (t diskThroughput) addMetrics(metrics map[string]Metric) {
	metrics["disk.system.read.mibps"] = t.read.metric()
	metrics["disk.system.write.mibps"] = t.write.metric()
}

func logicalDiskInstance(root, device string) string {
	if len(root) == 3 && root[1:] == `:\` {
		letter := root[0] | 0x20
		if letter >= 'a' && letter <= 'z' {
			return strings.ToUpper(root[:2])
		}
	}
	const prefix = `\Device\HarddiskVolume`
	number, ok := strings.CutPrefix(device, prefix)
	if !ok || number == "" || strings.ContainsFunc(number, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return "HarddiskVolume" + number
}
