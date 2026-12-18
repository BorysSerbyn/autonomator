package permissions

import "testing"

func TestOnlyMissingBlocks(t *testing.T) {
	if !Missing.Blocks() || NotChecked.Blocks() || Unknown.Blocks() || Unsupported.Blocks() || Granted.Blocks() {
		t.Fatal("only missing keeps anything from running")
	}
}
