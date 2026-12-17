package ui

import (
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/widgets"
)

// TestRunningLaneVerb582: every operation kind's running lane names its
// verb. A running Confirm read "[yay] …" (#582); a kind added without a
// verb fails here.
func TestRunningLaneVerb582(t *testing.T) {
	want := map[OperationKind]string{
		OpFetch:   "[yay] fetching…",
		OpAnalyze: "[yay] analyzing…",
		OpBuild:   "[yay] building…",
		OpConfirm: "[yay] confirming…",
		OpMerge:   "[yay] merging…",
		OpPublish: "[yay] publishing…",
	}
	for k := OperationKind(0); !strings.HasPrefix(k.String(), "kind("); k++ {
		text, ok := want[k]
		if !ok {
			t.Errorf("%s: no expected running text; add it here and to laneVerbs", k)
			continue
		}
		a := App{ops: OperationsQueue{}}
		a.ops.MarkStarted(Operation{Kind: k, Pkg: "yay"})
		panel := widgets.RenderOperationsPanel(a.operationsPanelLanes(), 100, "")
		if !strings.Contains(panel, text) {
			t.Errorf("%s: running lane lacks %q:\n%s", k, text, panel)
		}
	}
}
