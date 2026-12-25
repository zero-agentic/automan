package webconsole

import (
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLANCert(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	home, office := netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr("10.0.0.5")

	first, err := lanCert(dir, nil, []netip.Addr{home}, now)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, lanKeyFile)); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("key file: %v %v", fi, err)
	}

	// A restart reads the same one back.
	again, err := lanCert(dir, nil, []netip.Addr{home}, now)
	if err != nil {
		t.Fatal(err)
	}
	if again.Leaf.SerialNumber.Cmp(first.Leaf.SerialNumber) != 0 {
		t.Fatal("a restart made a new certificate")
	}

	// Another network: a new one that still names the first address.
	moved, err := lanCert(dir, again, []netip.Addr{office}, now)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Leaf.SerialNumber.Cmp(first.Leaf.SerialNumber) == 0 || !covers(moved.Leaf, []netip.Addr{home, office}, now) {
		t.Fatalf("after moving: %v", moved.Leaf.IPAddresses)
	}
	if back, _ := lanCert(dir, moved, []netip.Addr{home}, now); back != moved {
		t.Fatal("back home made a new certificate")
	}

	// Near its end, a new one.
	late := moved.Leaf.NotAfter.Add(-lanCertRenew / 2)
	if renewed, err := lanCert(dir, moved, []netip.Addr{home}, late); err != nil || renewed == moved || !covers(renewed.Leaf, []netip.Addr{home}, late) {
		t.Fatalf("near its end: %v", err)
	}
}
