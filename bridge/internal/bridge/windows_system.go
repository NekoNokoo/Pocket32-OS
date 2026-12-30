package bridge

type systemTelemetry struct {
	uptime, power, battery metricValue
}

func (s systemTelemetry) addMetrics(metrics map[string]Metric) {
	metrics["system.uptime.min"] = s.uptime.metric()
	metrics["system.power.state"] = s.power.metric()
	metrics["system.battery.percent"] = s.battery.metric()
}

// SYSTEM_POWER_STATUS from the Windows SDK.
type windowsPowerStatus struct {
	ac, flags, battery uint8
	_                  uint8
	_                  [2]uint32
}

func windowsPowerMetrics(status windowsPowerStatus, ok bool) systemTelemetry {
	if !ok {
		return systemTelemetry{}
	}
	const unknown, noBattery, charging = 255, 128, 8
	system := systemTelemetry{}
	batteryAbsent := status.flags != unknown && status.flags&noBattery != 0
	if !batteryAbsent && status.battery <= 100 {
		system.battery = metricValue{float64(status.battery), true}
	}
	switch status.ac {
	case 0:
		if !batteryAbsent {
			system.power = metricValue{0, true}
		}
	case 1:
		system.power = metricValue{1, true}
		if status.flags != unknown && !batteryAbsent && status.flags&charging != 0 {
			system.power.value = 2
		}
	}
	return system
}

func windowsUptime(milliseconds uint64) metricValue {
	return metricValue{float64(milliseconds / 60_000), true}
}
