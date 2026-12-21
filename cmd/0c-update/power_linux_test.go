//go:build !windows && !darwin

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
)

func writeSupply(t *testing.T, root, name string, attrs map[string]string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for k, v := range attrs {
		if err := os.WriteFile(filepath.Join(dir, k), []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// 桌機只接無線滑鼠時，滑鼠電池（scope=Device）不能當成電腦電量擋下更新。
func TestReadPowerIgnoresPeripheralBattery(t *testing.T) {
	root := t.TempDir()
	writeSupply(t, root, "hidpp_battery_0", map[string]string{"type": "Battery", "scope": "Device", "capacity": "34", "status": "Discharging"})
	var c autoupdate.Conditions
	readPower(&c, root)
	if c.BatteryKnown || c.Charging {
		t.Fatalf("周邊電池不列入：%+v", c)
	}
}

func TestReadPowerReadsSystemBattery(t *testing.T) {
	root := t.TempDir()
	writeSupply(t, root, "BAT0", map[string]string{"type": "Battery", "capacity": "20", "status": "Discharging"})
	writeSupply(t, root, "hidpp_battery_0", map[string]string{"type": "Battery", "scope": "Device", "capacity": "90", "status": "Charging"})
	var c autoupdate.Conditions
	readPower(&c, root)
	if !c.BatteryKnown || c.Battery != 20 || c.Charging {
		t.Fatalf("筆電電池照舊判斷，周邊充電不算：%+v", c)
	}
	writeSupply(t, root, "AC", map[string]string{"type": "Mains", "online": "1"})
	c = autoupdate.Conditions{}
	readPower(&c, root)
	if !c.Charging {
		t.Fatalf("接上電源算充電中：%+v", c)
	}
}
