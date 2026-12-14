package drives

import (
	"strings"
	"testing"
)

const sample = `{"blockdevices": [
 {"path":"/dev/sda","type":"disk","size":0,"hotplug":false,"rm":true,"label":null,"model":"SD/MMC CRW","mountpoint":null,"fstype":null,"tran":"usb"},
 {"path":"/dev/nvme0n1","type":"disk","size":256060514304,"hotplug":false,"rm":false,"label":null,"model":"SAMSUNG","mountpoint":null,"fstype":null,"tran":"nvme",
  "children":[{"path":"/dev/nvme0n1p1","type":"part","size":1000,"hotplug":false,"rm":false,"label":null,"model":null,"mountpoint":"/boot","fstype":"vfat","tran":null}]},
 {"path":"/dev/sdb","type":"disk","size":30752000000,"hotplug":"1","rm":"1","label":null,"model":"SanDisk Ultra ","mountpoint":null,"fstype":null,"tran":"usb",
  "children":[{"path":"/dev/sdb1","type":"part","size":30750000000,"hotplug":"1","rm":"1","label":"STICK","model":null,"mountpoint":"/run/media/u/STICK","fstype":"vfat","tran":null}]},
 {"path":"/dev/sdc","type":"disk","size":8000000000,"hotplug":true,"rm":false,"label":"RAW","model":null,"mountpoint":null,"fstype":"exfat","tran":"usb"}
]}`

func TestParse(t *testing.T) {
	ds, err := parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 {
		t.Fatalf("want 2 drives (empty reader and internal disk skipped), got %d", len(ds))
	}
	if ds[0].Model != "SanDisk Ultra" || len(ds[0].Parts) != 1 || ds[0].Parts[0].Mount != "/run/media/u/STICK" {
		t.Errorf("sdb parsed wrong: %+v", ds[0])
	}
	if len(ds[1].Parts) != 1 || ds[1].Parts[0].Path != "/dev/sdc" || ds[1].Parts[0].Label != "RAW" {
		t.Errorf("whole-disk filesystem not listed: %+v", ds[1])
	}
}

// lsblk nests partitions under their disk only when NAME is among the columns.
func TestColumnsHaveName(t *testing.T) {
	for _, c := range strings.Split(columns, ",") {
		if c == "NAME" {
			return
		}
	}
	t.Errorf("no NAME in %q", columns)
}

func TestHuman(t *testing.T) {
	for b, want := range map[int64]string{512: "512 B", 30_752_000_000: "30.8 GB", 1_000_204_886_016: "1.0 TB", 256_060_514_304: "256 GB"} {
		if got := human(b); got != want {
			t.Errorf("human(%d) = %q, want %q", b, got, want)
		}
	}
}
