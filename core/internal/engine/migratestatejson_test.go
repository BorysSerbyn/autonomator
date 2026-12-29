//go:build unix

package engine

import (
	"strings"
	"testing"
)

func TestWhatWasStillToForgetIsForgottenAsTheListGoes(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "backup", "secrets: [{name: token}]\n", "true\n")
	gone, again := []string{"stream/keys/token", "ping/on-key"}, "program/backup/token"
	store := keepingSecrets(t, a, append(gone, again)...)
	writeFile(t, a.Layout.formerState(), `{"keychain": ["stream/keys/token", "ping/on-key", "`+again+`"]}`)
	a = asIfBefore(t, a, noStateFile)
	if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], "the keychain is locked") {
		t.Fatalf("with the keychain locked it says %q", left)
	}
	store.locked = false
	a = a.reloaded(t)
	if left := stillStored(t, a, append(gone, again)...); len(left) != 1 || left[0] != again || len(a.Layout.leftUnconverted()) != 0 {
		t.Fatalf("still stored: %q, left %q", left, a.Layout.leftUnconverted())
	}
	if exists(a.Layout.formerState()) {
		t.Fatal("state.json is still there")
	}
}

func TestAStateJSONThatCantBeReadIsSetAsideAsItGoes(t *testing.T) {
	a := testApp(t)
	writeFile(t, a.Layout.formerState(), `{"core": `)
	a = asIfBefore(t, a, noStateFile)
	if said := folderProblem(t, a, "state.json couldn't be read"); said == nil || exists(a.Layout.formerState()) {
		t.Fatalf("it says %+v, still there: %v", said, exists(a.Layout.formerState()))
	}
}
