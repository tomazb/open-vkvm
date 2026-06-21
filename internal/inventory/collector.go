package inventory

import (
	"context"
	"os"
	"os/exec"
)

type Collector struct {
	LSBLKPath string
	QEMUPath  string
	KVMPath   string
}

func NewCollector() Collector {
	return Collector{
		LSBLKPath: "lsblk",
		QEMUPath:  "qemu-system-x86_64",
		KVMPath:   "/dev/kvm",
	}
}

func (c Collector) Collect(ctx context.Context) (HostInventory, error) {
	lsblkPath := c.LSBLKPath
	if lsblkPath == "" {
		lsblkPath = "lsblk"
	}
	raw, err := exec.CommandContext(ctx, lsblkPath, "--json", "--bytes", "--output", "NAME,PATH,TYPE,SIZE,RO,RM,MOUNTPOINT,FSTYPE,UUID,LABEL").Output()
	if err != nil {
		return HostInventory{}, err
	}
	disks, err := ParseLSBLKJSON(raw)
	if err != nil {
		return HostInventory{}, err
	}
	qemuPath, _ := exec.LookPath(defaultString(c.QEMUPath, "qemu-system-x86_64"))
	_, kvmErr := os.Stat(defaultString(c.KVMPath, "/dev/kvm"))
	return HostInventory{
		Disks:        disks,
		KVMAvailable: kvmErr == nil,
		QEMUPath:     qemuPath,
	}, nil
}

func defaultString(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
