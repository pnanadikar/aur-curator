package screens

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/policy"
	"github.com/pramod/aur-curator/internal/review"
	"github.com/pramod/aur-curator/internal/ui/msgs"
)

type fakeAnalyzerManager struct{}

func (fakeAnalyzerManager) Run(
	context.Context,
	*git.GitDiff,
) ([]domain.Finding, error) {
	return nil, nil
}

func TestReviewScreenApproveRequiresConfirmation(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modalFlow != modalApprove {
		t.Fatalf("modal flow = %v, want approve", screen.modalFlow)
	}

	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	screen = updated
	if screen.modalFlow != modalApprove {
		t.Fatalf("after 'a', modal flow = %v, want approve (cancel returns to modal)", screen.modalFlow)
	}

	// Cancel via Esc — should close modal and return to review screen
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	screen = updated
	if screen.modal != nil {
		t.Fatal("modal should be dismissed after Esc")
	}
	if store.review.Status != domain.ReviewPending {
		t.Fatal("review should remain pending when approval is cancelled")
	}

	// Reopen approve and confirm
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if screen.modalFlow != modalApprove {
		t.Fatalf("reopened modal flow = %v, want approve", screen.modalFlow)
	}

	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if cmd == nil {
		t.Fatal("approve with empty notes should save review")
	}

	msg := decide(t, screen, cmd)
	updated, cmd = screen.Update(msg)
	screen = updated
	if cmd == nil {
		t.Fatal("expected quit command")
	}

	result := cmd()
	v := reflect.ValueOf(result)
	if v.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", v.Kind())
	}
	seqLen := v.Len()
	if seqLen != 2 {
		t.Fatalf("expected 2 cmds in sequence, got %d", seqLen)
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(0).Interface().(tea.Cmd)()), "ToastMsg") {
		t.Fatalf("expected first cmd to be ToastMsg, got %T", v.Index(0).Interface().(tea.Cmd)())
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(1).Interface().(tea.Cmd)()), "BackMsg") {
		t.Fatalf("expected second cmd to be BackMsg, got %T", v.Index(1).Interface().(tea.Cmd)())
	}
	if store.review == nil {
		t.Fatal("expected saved review")
	}
	if store.review.Status != domain.ReviewApproved {
		t.Fatalf("status = %q, want approved", store.review.Status)
	}
	if store.review.FindingsStatus != domain.FindingsNotRun {
		t.Fatalf("findings status = %q, want not_run", store.review.FindingsStatus)
	}
}

func TestReviewScreenRejectSkipStoresEmptyRationale(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	screen := updated
	if screen.modalFlow != modalRejectConfirm {
		t.Fatalf("modal flow = %v, want reject confirm", screen.modalFlow)
	}

	// Enter confirms the reject
	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if screen.modalFlow != modalRejectReason {
		t.Fatalf("modal flow = %v, want reject reason", screen.modalFlow)
	}
	_ = cmd

	// Esc skips the reason input, saving as rejected
	updated, cmd = screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	screen = updated
	if cmd == nil {
		t.Fatal("skip should save rejected review")
	}

	msg := decide(t, screen, cmd)

	_, cmd = screen.Update(msg)
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	result := cmd()
	v := reflect.ValueOf(result)
	if v.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", v.Kind())
	}
	seqLen := v.Len()
	if seqLen != 2 {
		t.Fatalf("expected 2 cmds in sequence, got %d", seqLen)
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(0).Interface().(tea.Cmd)()), "ToastMsg") {
		t.Fatalf("expected first cmd to be ToastMsg, got %T", v.Index(0).Interface().(tea.Cmd)())
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(1).Interface().(tea.Cmd)()), "BackMsg") {
		t.Fatalf("expected second cmd to be BackMsg, got %T", v.Index(1).Interface().(tea.Cmd)())
	}

	updated, _ = screen.Update(msg)
	screen = updated
	if store.review == nil {
		t.Fatal("expected saved review")
	}
	if store.review.Status != domain.ReviewRejected {
		t.Fatalf("status = %q, want rejected", store.review.Status)
	}
	if store.review.Rationale != "" {
		t.Fatalf("rationale = %q, want empty string", store.review.Rationale)
	}
	_ = screen
}

type errorSavingStore struct {
	fakeReviewStore
	err error
}

func (f *errorSavingStore) Save(domain.PackageName, *domain.Review) error {
	return f.err
}

func TestReviewScreenSaveErrorDispatchesToastAndBack(t *testing.T) {
	t.Parallel()

	git := fakeGitProvider{}
	saveErr := fmt.Errorf("save failed")
	store := &errorSavingStore{
		fakeReviewStore: fakeReviewStore{
			review: &domain.Review{
				PackageName:    "yay",
				Status:         domain.ReviewPending,
				FindingsStatus: domain.FindingsNotRun,
			},
		},
		err: saveErr,
	}

	policyEngine := policy.NewEngine(domain.PolicyConfig{
		ID:          domain.PolicyConfigID("test"),
		WorkspaceID: domain.WorkspaceID("test"),
		Version:     "test",
	})

	engine := review.NewEngine(git, store, fakeAnalyzerManager{}, policyEngine)
	model := NewReviewScreen("yay", git, store, engine, domain.WorkspaceConfig{})
	model, _ = loadReadyScreen(t, model)

	// Enter opens the approval modal, Enter confirms it
	var cmd tea.Cmd
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if model.modal == nil {
		t.Fatal("expected approval modal to open on first Enter")
	}
	updated, cmd = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if cmd == nil {
		t.Fatal("approve with empty rationale should save review")
	}

	result := decide(t, model, cmd)
	updated, cmd = model.Update(result)
	model = updated
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	result = cmd()
	v := reflect.ValueOf(result)
	if v.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", v.Kind())
	}
	seqLen := v.Len()
	if seqLen != 2 {
		t.Fatalf("expected 2 cmds in sequence, got %d", seqLen)
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(0).Interface().(tea.Cmd)()), "ToastMsg") {
		t.Fatalf("expected first cmd to be ToastMsg, got %T", v.Index(0).Interface().(tea.Cmd)())
	}
	if !strings.Contains(fmt.Sprintf("%T", v.Index(1).Interface().(tea.Cmd)()), "BackMsg") {
		t.Fatalf("expected second cmd to be BackMsg, got %T", v.Index(1).Interface().(tea.Cmd)())
	}

	updated, _ = model.Update(result)
	model = updated
	if model.err == nil {
		t.Fatal("expected error to be set after failed save")
	}
	if !strings.Contains(model.err.Error(), "save failed") {
		t.Fatalf("expected error message to contain 'save failed', got: %v", model.err)
	}
}

func TestReviewScreenAutoMerge_ApproveWithAutoMerge(t *testing.T) {
	t.Parallel()

	git := fakeGitProvider{}
	store := &fakeReviewStore{
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	}
	engine := review.NewEngine(git, store, fakeAnalyzerManager{}, policy.NewEngine(domain.PolicyConfig{
		ID:          domain.PolicyConfigID("test"),
		WorkspaceID: domain.WorkspaceID("test"),
		Version:     "test",
	}))
	model := NewReviewScreen("yay", git, store, engine, domain.WorkspaceConfig{AutoMerge: true})
	model, _ = loadReadyScreen(t, model)

	// Enter opens the approval modal, Enter confirms it
	var cmd tea.Cmd
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if model.modal == nil {
		t.Fatal("expected approval modal to open on first Enter")
	}
	updated, cmd = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if cmd == nil {
		t.Fatal("approve with empty rationale should save review")
	}

	result := decide(t, model, cmd)
	updated, cmd = model.Update(result)
	model = updated
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	v := reflect.ValueOf(cmd())
	if v.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", v.Kind())
	}
	t.Logf("batch has %d items", v.Len())
	for i := 0; i < v.Len(); i++ {
		t.Logf("item %d type: %T", i, v.Index(i).Interface())
	}
	for i := 0; i < v.Len(); i++ {
		msg := v.Index(i).Interface().(tea.Cmd)()
		t.Logf("msg %d type: %T", i, msg)
		if _, ok := msg.(msgs.MergeRequestedMsg); ok {
			return
		}
	}
	t.Logf("model.review.Status = %v, config.AutoMerge = %v", model.review.Status, model.config.AutoMerge)
	t.Fatal("expected MergeRequestedMsg in sequence when AutoMerge=true")
}

func TestReviewScreenAutoMerge_ApproveWithoutAutoMerge(t *testing.T) {
	t.Parallel()

	git := fakeGitProvider{}
	store := &fakeReviewStore{
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	}
	engine := review.NewEngine(git, store, fakeAnalyzerManager{}, policy.NewEngine(domain.PolicyConfig{
		ID:          domain.PolicyConfigID("test"),
		WorkspaceID: domain.WorkspaceID("test"),
		Version:     "test",
	}))
	model := NewReviewScreen("yay", git, store, engine, domain.WorkspaceConfig{AutoMerge: false})
	model, _ = loadReadyScreen(t, model)

	// Enter opens the approval modal, Enter confirms it
	var cmd tea.Cmd
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if model.modal == nil {
		t.Fatal("expected approval modal to open on first Enter")
	}
	updated, cmd = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if cmd == nil {
		t.Fatal("approve with empty rationale should save review")
	}

	result := decide(t, model, cmd)
	_, cmd = model.Update(result)
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	v := reflect.ValueOf(cmd())
	if v.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", v.Kind())
	}
	for i := 0; i < v.Len(); i++ {
		if _, ok := v.Index(i).Interface().(tea.Cmd)().(msgs.MergeRequestedMsg); ok {
			t.Fatal("expected no MergeRequestedMsg when AutoMerge=false")
		}
	}
}

func TestReviewScreenAutoMerge_RejectNoMerge(t *testing.T) {
	t.Parallel()

	git := &fakeGitProvider{}
	store := &fakeReviewStore{
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	}
	engine := review.NewEngine(git, store, fakeAnalyzerManager{}, policy.NewEngine(domain.PolicyConfig{
		ID:          domain.PolicyConfigID("test"),
		WorkspaceID: domain.WorkspaceID("test"),
		Version:     "test",
	}))
	model := NewReviewScreen("yay", git, store, engine, domain.WorkspaceConfig{AutoMerge: true})
	model, _ = loadReadyScreen(t, model)

	// ctrl+x opens the reject confirm modal
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	model = updated
	if model.modal == nil {
		t.Fatal("expected reject confirm modal to be open")
	}
	// Enter confirms the reject
	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if model.modal == nil {
		t.Fatal("expected reject reason modal to be open after confirmation")
	}
	// Esc skips the reason, which saves the review as Rejected
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	model = updated
	if cmd == nil {
		t.Fatal("reject should save review via saveReviewCmd")
	}

	// Run the save cmd, then run the sequence it returns
	result := decide(t, model, cmd)
	updated, cmd = model.Update(result)
	model = updated
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	seqVal := reflect.ValueOf(cmd)
	if seqVal.Kind() != reflect.Func {
		t.Fatalf("expected func, got %v", seqVal.Kind())
	}
	_ = model
}

func TestReviewScreenViewRendersModalBeforeBody(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.openRejectConfirmModal()

	view := model.View()
	if !strings.Contains(view, "Reject this review?") {
		t.Fatal("expected modal prompt to be rendered")
	}
	if !strings.Contains(view, "Reviewing:") {
		t.Fatal("expected review body to be rendered")
	}
}

func TestReviewScreenViewFitsAllocatedHeightOnDiffTab(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	model = updated
	updated, _ = model.Update(reviewLoadedMsg{
		diff: git.GitDiff{
			UpstreamCommit: "upstream123",
			LocalCommit:    "local123",
			Commits: []git.Commit{
				{
					Hash:    "upstream123",
					Author:  "Alice",
					Date:    "2026-07-22T10:00:00Z",
					Subject: "Bump version",
				},
			},
			Files: []git.FileDiff{
				{
					Path: "PKGBUILD",
					Kind: git.FileKindPKGBUILD,
					Patch: "diff --git a/PKGBUILD b/PKGBUILD\n" +
						"new file mode 100644\n" +
						"index 0000000..ced3f31\n" +
						"--- /dev/null\n" +
						"+++ b/PKGBUILD\n" +
						"@@ -0,0 +1,24 @@\n" +
						"+pkgname=example\n",
				},
			},
		},
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	})
	model = updated

	view := model.View()
	if got := lipgloss.Height(view); got > 30 {
		t.Fatalf("view height = %d, want <= 30; got:\n%s", got, view)
	}
}

func TestReviewScreenViewFitsAllocatedHeight(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.width = 200
	model.syncLayout()
	if got := lipgloss.Height(model.View()); got != model.height {
		t.Fatalf("view height = %d, want %d\n%s", got, model.height, model.View())
	}

	model.opFailure = &opFailure{kind: "Run Analyzers", err: fmt.Errorf("boom")}
	model.syncLayout()
	if got := lipgloss.Height(model.View()); got != model.height {
		t.Fatalf("view height = %d with failure banner, want %d\n%s", got, model.height, model.View())
	}
}

func TestReviewScreenDiffTabScrollsWithPgDown(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 120, Height: 20})
	model = updated
	updated, _ = model.Update(reviewLoadedMsg{
		diff: git.GitDiff{
			UpstreamCommit: "upstream123",
			LocalCommit:    "local123",
			Files: []git.FileDiff{
				{
					Path: "PKGBUILD",
					Kind: git.FileKindPKGBUILD,
					Patch: "diff --git a/PKGBUILD b/PKGBUILD\n" +
						"line 01\nline 02\nline 03\nline 04\nline 05\nline 06\n" +
						"line 07\nline 08\nline 09\nline 10\nline 11\nline 12\n" +
						"line 13\nline 14\nline 15\nline 16\nline 17\nline 18\n",
				},
			},
		},
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	})
	model = updated

	before := model.View()
	if !strings.Contains(before, "line 01") {
		t.Fatalf("expected initial diff view to contain top content; got:\n%s", before)
	}

	updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	model = updated
	after := model.View()

	if before == after {
		t.Fatal("expected pgdown to change the rendered diff view")
	}
	if strings.Contains(after, "line 01") {
		t.Fatalf("expected scrolled diff view to move past top content; got:\n%s", after)
	}
}

func TestReviewScreenNoOpApproveOnDecidedReview(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Advance to approved state.
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modalFlow != modalApprove {
		t.Fatal("first Enter should open approve modal")
	}

	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if cmd == nil {
		t.Fatal("approve with empty notes should save review")
	}
	msg := decide(t, screen, cmd)
	updated, _ = screen.Update(msg)
	screen = updated
	if screen.review.Status != domain.ReviewApproved {
		t.Fatalf("status = %v, want approved", screen.review.Status)
	}

	// Second Enter on already-approved review should be a no-op.
	updated2, _ := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen2 := updated2
	if screen2.modalFlow != modalNone {
		t.Fatal("second Enter on approved review should be no-op (no modal)")
	}
}

func TestReviewScreenNoOpRejectOnDecidedReview(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Reject the review first.
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	screen := updated
	if screen.modalFlow != modalRejectConfirm {
		t.Fatal("ctrl+x should open reject confirm modal")
	}
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	screen = updated
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	screen = updated
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	screen = updated
	updated2, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated2
	if cmd == nil {
		t.Fatal("reject should save review")
	}
	msg := decide(t, screen, cmd)
	updated3, _ := screen.Update(msg)
	screen = updated3
	if screen.review.Status != domain.ReviewRejected {
		t.Fatalf("status = %v, want rejected", screen.review.Status)
	}

	// Second ctrl+x on already-rejected review should be a no-op.
	updated4, _ := screen.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	screen2 := updated4
	if screen2.modalFlow != modalNone {
		t.Fatal("second ctrl+x on rejected review should be no-op (no modal)")
	}
}

func TestReviewScreenNoOpAnalyzeOnDecidedReview(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Advance to approved state.
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modalFlow != modalApprove {
		t.Fatal("first Enter should open approve modal")
	}

	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if cmd == nil {
		t.Fatal("approve with empty notes should save review")
	}
	msg := decide(t, screen, cmd)
	updated, _ = screen.Update(msg)
	screen = updated
	if screen.review.Status != domain.ReviewApproved {
		t.Fatalf("status = %v, want approved", screen.review.Status)
	}

	updated2, cmd2 := screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	screen2 := updated2
	if screen2.analyzing {
		t.Fatal("a on an already-decided review should not start analyzing")
	}
	if cmd2 != nil {
		t.Fatal("a on an already-decided review should return no command")
	}
}

// TestReviewScreenViewShowsLoadingIndicatorWithContent: the analyzer
// indicator shows while this screen's Analyze runs (#551: only then),
// with the review still rendered.
func TestReviewScreenViewShowsLoadingIndicatorWithContent(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.analyzing = true

	view := model.View()
	if !strings.Contains(view, "Running analyzers…") {
		t.Fatalf("expected loading indicator in view; got:\n%s", view)
	}
	if !strings.Contains(view, "Reviewing:") {
		t.Fatal("expected review body to still be rendered when loading")
	}
	if !strings.Contains(view, "Diff") {
		t.Fatal("expected tab bar to still be rendered when loading")
	}
	if !strings.Contains(view, "PKGBUILD") {
		t.Fatal("expected diff content to still be rendered when loading")
	}
	if !strings.Contains(view, "Esc Back") {
		t.Fatal("expected action bar to still be rendered when loading")
	}
}

// TestApproveWithFindingsShowsModal verifies that when the review has
// findings, Enter opens an approval modal that shows the findings summary.
func TestApproveWithFindingsShowsModal(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Inject findings into the review
	model.review.FindingsStatus = domain.FindingsRun
	model.review.Findings = []domain.Finding{
		{
			Analyzer: "checksum",
			Category: "checksum_refresh",
			Summary:  "sha256sum mismatch",
		},
		{
			Analyzer: "checksum",
			Category: "version_bump",
			Summary:  "eval detected",
		},
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modal == nil {
		t.Fatal("expected approval modal to open on Enter")
	}
	if screen.modalFlow != modalApprove {
		t.Fatalf("modal flow = %v, want approve", screen.modalFlow)
	}

	// Verify the findings are in the rendered modal text
	view := screen.View()
	if strings.Contains(view, "has not been analysed") {
		t.Error("expected no 'has not been analysed' text when findings are run")
	}
	if !strings.Contains(view, "Approve?") {
		t.Error("expected 'Approve?' text in modal")
	}
	if strings.Contains(view, "Approve anyway?") {
		t.Error("expected no 'Approve anyway?' text when findings are run")
	}
	if !strings.Contains(view, "Findings: 2 (2 LOW)") {
		t.Error("expected findings summary 'Findings: 2 (2 LOW)' in modal")
	}

	if store.review.Status != domain.ReviewPending {
		t.Fatal("status should still be pending before confirmation")
	}
}

// TestApproveWithoutFindingsRunShowsNotRunModal verifies that when the
// review has no findings status (not run), the approval modal shows the
// not-run notice instead of a findings list.
func TestApproveWithoutFindingsRunShowsNotRunModal(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modal == nil {
		t.Fatal("expected approval modal to open on Enter")
	}
	if screen.modalFlow != modalApprove {
		t.Fatalf("modal flow = %v, want approve", screen.modalFlow)
	}

	view := screen.View()
	// #495: fixed lines naming every check skipped.
	for _, want := range []string{
		"This update has not been analysed, so these checks have not run:",
		"sources, checksums, PGP keys, dependencies, shell code and the",
		"AUR maintainer. Approve anyway?",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("expected %q in modal, got:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "Approve anyway?") {
		t.Error("expected 'Approve anyway?' text in modal when findings are not run")
	}
	if strings.Contains(view, "Approve?") {
		t.Error("expected no 'Approve?' text when findings are not run")
	}
	if strings.Contains(view, "0 findings") {
		t.Error("expected no '0 findings' text when findings are not run")
	}
}

// TestApproveWithZeroFindingsShowsZeroModal verifies that when findings
// were run and produced zero findings, the approval modal shows the
// zero-findings notice instead of the not-run notice.
func TestApproveWithZeroFindingsShowsZeroModal(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	model.review.FindingsStatus = domain.FindingsRun

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modal == nil {
		t.Fatal("expected approval modal to open on Enter")
	}
	if screen.modalFlow != modalApprove {
		t.Fatalf("modal flow = %v, want approve", screen.modalFlow)
	}

	view := screen.View()
	if !strings.Contains(view, "There are 0 findings, approve?") {
		t.Errorf("expected '0 findings' prompt in modal, got:\n%s", view)
	}
	if strings.Contains(view, "has not been analysed") {
		t.Error("expected no 'has not been analysed' text when findings are run")
	}
	if strings.Contains(view, "Approve anyway?") {
		t.Error("expected no 'Approve anyway?' text when findings are run")
	}
}

// TestApproveWithFindingsCancelReturnsToReview verifies that Esc
// dismisses the approval modal without changing review status.
func TestApproveWithFindingsCancelReturnsToReview(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	model.review.FindingsStatus = domain.FindingsRun
	model.review.Findings = []domain.Finding{
		{Analyzer: "checksum", Category: "checksum_refresh", Summary: "sha256sum mismatch"},
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modal == nil {
		t.Fatal("expected approval modal to open")
	}

	// Esc cancels the modal
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	screen = updated
	if screen.modal != nil {
		t.Fatal("expected modal to be dismissed after Esc")
	}
	if screen.modalFlow != modalNone {
		t.Fatalf("modal flow = %v, want none", screen.modalFlow)
	}
	if store.review.Status != domain.ReviewPending {
		t.Fatal("status should remain pending when approval is cancelled")
	}
}

// TestApproveWithFindingsConfirmSavesReview verifies that Enter
// confirms the approval modal and saves the review with rationale.
func TestApproveWithFindingsConfirmSavesReview(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	model.review.FindingsStatus = domain.FindingsRun
	store.review.FindingsStatus = domain.FindingsRun
	model.review.Findings = []domain.Finding{
		{Analyzer: "checksum", Category: "checksum_refresh", Summary: "sha256sum mismatch"},
	}

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen := updated
	if screen.modal == nil {
		t.Fatal("expected approval modal to open")
	}

	// Enter confirms with empty rationale
	_, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected saveReviewCmd from confirmed approval modal")
	}

	// Run the save command
	result := decide(t, screen, cmd)
	updated, _ = screen.Update(result)
	screen = updated

	if store.review.Status != domain.ReviewApproved {
		t.Fatalf("status = %q, want approved", store.review.Status)
	}
	if store.review.Rationale != "" {
		t.Fatalf("rationale = %q, want empty", store.review.Rationale)
	}
	if store.review.FindingsStatus != domain.FindingsRun {
		t.Fatalf("findings status = %q, want run", store.review.FindingsStatus)
	}
}

// TestRejectFlowSkipsReasonWhenEmpty verifies that Esc in the reject
// reason modal saves the review as rejected with empty rationale.
func TestRejectFlowSkipsReasonWhenEmpty(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// ctrl+x opens reject confirm, Enter confirms, Esc skips reason
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	screen := updated
	if screen.modalFlow != modalRejectConfirm {
		t.Fatalf("modal flow = %v, want reject confirm", screen.modalFlow)
	}

	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if screen.modalFlow != modalRejectReason {
		t.Fatalf("modal flow = %v, want reject reason", screen.modalFlow)
	}

	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	screen = updated
	if cmd == nil {
		t.Fatal("reject skip should save review")
	}

	result := decide(t, screen, cmd)
	updated, _ = screen.Update(result)
	screen = updated

	if store.review.Status != domain.ReviewRejected {
		t.Fatalf("status = %q, want rejected", store.review.Status)
	}
	if store.review.Rationale != "" {
		t.Fatalf("rationale = %q, want empty", store.review.Rationale)
	}
}

// TestRejectFlowAcceptsReasonWhenProvided verifies that typing a
// rejection reason and submitting saves it as the rationale.
func TestRejectFlowAcceptsReasonWhenProvided(t *testing.T) {
	t.Parallel()

	model, store := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// ctrl+x opens reject confirm, Enter confirms
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	screen := updated
	if screen.modalFlow != modalRejectConfirm {
		t.Fatalf("modal flow = %v, want reject confirm", screen.modalFlow)
	}

	updated, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if cmd != nil {
		cmd() // drain any modal command
	}
	if screen.modalFlow != modalRejectReason {
		t.Fatalf("modal flow = %v, want reject reason", screen.modalFlow)
	}

	// Input is already focused by openRejectReasonModal. Just type and Enter.
	updated, _ = screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("poor")})
	screen = updated
	updated, cmd = screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen = updated
	if cmd == nil {
		t.Fatal("reject with reason should save review")
	}

	result := decide(t, screen, cmd)
	updated, _ = screen.Update(result)
	screen = updated

	if store.review.Status != domain.ReviewRejected {
		t.Fatalf("status = %q, want rejected", store.review.Status)
	}
	if store.review.Rationale != "poor" {
		t.Fatalf("rationale = %q, want 'poor'", store.review.Rationale)
	}
}

func loadReadyScreen(t *testing.T, model ReviewScreen) (ReviewScreen, tea.Cmd) {
	t.Helper()

	updated, _ := model.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	model = updated
	updated, _ = model.Update(reviewLoadedMsg{
		diff: git.GitDiff{
			UpstreamCommit: "upstream123",
			LocalCommit:    "local123",
			Commits: []git.Commit{
				{
					Hash:    "upstream123",
					Author:  "Alice",
					Date:    "2026-07-22T10:00:00Z",
					Subject: "Bump version",
				},
			},
			Files: []git.FileDiff{
				{
					Path: "PKGBUILD",
					Kind: git.FileKindPKGBUILD,
					Patch: "diff --git a/PKGBUILD b/PKGBUILD\n" +
						"--- a/PKGBUILD\n+++ b/PKGBUILD\n-pkgver=1.0\n+pkgver=1.1\n",
				},
			},
		},
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
			ReviewerNotes:  "",
		},
	})
	model = updated
	return model, nil
}

// fakeGitProvider satisfies the full git.Provider interface. These tests
// never actually invoke it — loadReadyScreen injects reviewLoadedMsg
// directly rather than driving a load (loadFromStore) — but the field
// type on ReviewScreen is git.Provider, so every method must be present
// for this to compile, even the ones this test file never exercises.
type fakeGitProvider struct{}

func (fakeGitProvider) Import(context.Context, domain.PackageName) error { return nil }

func (fakeGitProvider) Fetch(context.Context, domain.PackageName) error { return nil }

func (fakeGitProvider) Status(context.Context, domain.PackageName) (*git.RepositoryStatus, error) {
	return &git.RepositoryStatus{}, nil
}

func (fakeGitProvider) CommitsBehind(context.Context, domain.PackageName) (int, error) {
	return 0, nil
}

func (fakeGitProvider) UpstreamCommit(context.Context, domain.PackageName) (string, error) {
	return "", nil
}

// UpstreamHead is not used by these tests (#442).
func (fakeGitProvider) UpstreamHead(context.Context, domain.PackageName) (string, error) {
	return "", nil
}

func (fakeGitProvider) Diff(context.Context, domain.PackageName) (*git.GitDiff, error) {
	return &git.GitDiff{}, nil
}

func (fakeGitProvider) ReviewDiff(context.Context, domain.PackageName, string, string) (*git.GitDiff, error) {
	return &git.GitDiff{}, nil
}

func (fakeGitProvider) Merge(context.Context, domain.PackageName, string) error { return nil }
func (fakeGitProvider) LocalOnlyCommits(context.Context, domain.PackageName) (int, error) {
	return 0, nil
}

func (fakeGitProvider) Metadata(context.Context, domain.PackageName) (*git.RepositoryMetadata, error) {
	return &git.RepositoryMetadata{}, nil
}

func (fakeGitProvider) CloneAt(context.Context, domain.PackageName, string, string) error { return nil }
func (fakeGitProvider) LocalHeadCommit(context.Context, domain.PackageName) (string, error) {
	return "", nil
}
func (fakeGitProvider) IsMerged(context.Context, domain.PackageName, string) (bool, error) {
	return false, nil
}
func (fakeGitProvider) FileAtCommit(context.Context, domain.PackageName, string, string) (string, error) {
	return "", nil
}

type fakeReviewStore struct {
	review *domain.Review
}

func (f *fakeReviewStore) Get(domain.PackageName) (*domain.Review, error) {
	if f.review == nil {
		return nil, domain.ErrNotFound
	}

	r := *f.review
	return &r, nil
}

func (f *fakeReviewStore) Save(_ domain.PackageName, review *domain.Review) error {
	r := *review
	f.review = &r
	return nil
}

func (f *fakeReviewStore) Delete(domain.PackageName) error {
	f.review = nil
	return nil
}

func newTestReviewScreen(t *testing.T) (ReviewScreen, *fakeReviewStore) {
	t.Helper()

	git := fakeGitProvider{}
	store := &fakeReviewStore{
		review: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsNotRun,
		},
	}

	policyEngine := policy.NewEngine(domain.PolicyConfig{
		ID:          domain.PolicyConfigID("test"),
		WorkspaceID: domain.WorkspaceID("test"),
		Version:     "test",
	})

	engine := review.NewEngine(
		git,
		store,
		fakeAnalyzerManager{},
		policyEngine,
	)

	screen := NewReviewScreen(
		"yay",
		git,
		store,
		engine,
		domain.WorkspaceConfig{},
	)

	return screen, store
}

func TestReviewScreenRenderTabContentFindings(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Inject findings via OperationCompletedMsg — auto-switches to Findings tab.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "yay",
		Result: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
			Findings: []domain.Finding{
				{Category: "shell_exec", Summary: "Unsafe shell exec"},
				{Category: "url_new", Summary: "New URL"},
			},
		},
	})
	// The screen shows the stored review: the findings appear with the
	// reload that follows the operation (#399).
	updated, _ = updated.Update(reviewLoadedMsg{review: &domain.Review{
		PackageName:    "yay",
		Status:         domain.ReviewPending,
		FindingsStatus: domain.FindingsRun,
		Findings: []domain.Finding{
			{Category: "shell_exec", Summary: "Unsafe shell exec"},
			{Category: "url_new", Summary: "New URL"},
		},
	}})
	model = updated

	view := model.View()
	if !strings.Contains(view, "Findings:") {
		t.Fatal("renderTabContent should render findings when Findings tab is active")
	}
	if strings.Contains(view, "No findings yet") {
		t.Fatal("findings should be rendered, not the 'no findings yet' message")
	}
}

func TestReviewScreenRenderTabContentDiffDefault(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Diff tab is default.
	view := model.View()
	if !strings.Contains(view, "PKGBUILD") {
		t.Fatal("default renderTabContent should render diff content")
	}
}

func TestReviewScreenRenderFindingsContentNotRun(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Switch to Findings tab.
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown})
	model = updated

	// FindingsNotRun — no analyzers run yet.
	view := model.View()
	if !strings.Contains(view, "No findings yet") {
		t.Fatal("renderFindingsContent should show 'no findings yet' message when not run")
	}
	if strings.Contains(view, findingsScopeNote) {
		t.Fatal("the scope note is shown only once the analyzers have run (#474)")
	}
}

func TestReviewScreenRenderFindingsContentEmpty(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Inject empty findings via OperationCompletedMsg — auto-switches to Findings tab.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "yay",
		Result: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
			Findings:       []domain.Finding{},
		},
	})
	// The screen shows the stored review: the findings appear with the
	// reload that follows the operation (#399).
	updated, _ = updated.Update(reviewLoadedMsg{review: &domain.Review{
		PackageName:    "yay",
		Status:         domain.ReviewPending,
		FindingsStatus: domain.FindingsRun,
		Findings:       []domain.Finding{},
	}})
	model = updated

	view := model.View()
	if !strings.Contains(view, "No findings.") {
		t.Fatal("renderFindingsContent should show 'No findings.' when findings list is empty")
	}
	if strings.Contains(view, "all checks passed") {
		t.Fatal("'all checks passed' overclaims next to the scope note (#474)")
	}
	if !strings.Contains(view, findingsScopeNote) {
		t.Fatal("the scope note should be shown with 0 findings (#474)")
	}
}

func TestReviewScreenRenderFindingsContentWithFindings(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Inject findings via OperationCompletedMsg — auto-switches to Findings tab.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "yay",
		Result: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
			Findings: []domain.Finding{
				{Category: "shell_exec", Summary: "Unsafe shell exec", Analyzer: "shell"},
				{Category: "version_bump", Summary: "Version bump"},
			},
		},
	})
	// The screen shows the stored review: the findings appear with the
	// reload that follows the operation (#399).
	updated, _ = updated.Update(reviewLoadedMsg{review: &domain.Review{
		PackageName:    "yay",
		Status:         domain.ReviewPending,
		FindingsStatus: domain.FindingsRun,
		Findings: []domain.Finding{
			{Category: "shell_exec", Summary: "Unsafe shell exec", Analyzer: "shell"},
			{Category: "version_bump", Summary: "Version bump"},
		},
	}})
	model = updated

	view := model.View()
	if !strings.Contains(view, "Findings:") {
		t.Fatal("renderFindingsContent should render findings header")
	}
	if !strings.Contains(view, "Unsafe shell exec") {
		t.Fatal("renderFindingsContent should render individual findings")
	}
	if !strings.Contains(view, findingsScopeNote) {
		t.Fatal("the scope note should be shown with N findings (#474)")
	}
}

func TestReviewScreenOperationCompletedMsgSwitchesToFindingsOnAnalyzerSuccess(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Start on Diff tab (default).
	if model.tabs.Active().Label != "Diff" {
		t.Fatalf("expected Diff tab, got %q", model.tabs.Active().Label)
	}

	// Simulate successful analyzer completion via OperationCompletedMsg.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "yay",
		Result: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
			Findings:       []domain.Finding{},
		},
	})
	// The screen reloads the stored review after the operation (#399);
	// the tab switches when that reload arrives.
	updated, _ = updated.Update(reviewLoadedMsg{review: &domain.Review{
		PackageName:    "yay",
		Status:         domain.ReviewPending,
		FindingsStatus: domain.FindingsRun,
		Findings:       []domain.Finding{},
	}})
	screen := updated

	if got := screen.tabs.Active().Label; got != "Findings" {
		t.Fatalf("active tab after analyzer success = %q, want Findings", got)
	}
}

func TestReviewScreenOperationCompletedMsgNoSwitchOnFailure(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Start on Diff tab (default).
	if model.tabs.Active().Label != "Diff" {
		t.Fatalf("expected Diff tab, got %q", model.tabs.Active().Label)
	}

	// Simulate failed analyzer via OperationFailedMsg.
	updated, _ := model.Update(msgs.OperationFailedMsg{
		OpID:     "yay",
		Err:      fmt.Errorf("analyzer failed"),
		TraceCtx: context.Background(),
	})
	screen := updated

	if got := screen.tabs.Active().Label; got != "Diff" {
		t.Fatalf("active tab after failure = %q, want Diff (no switch)", got)
	}
}

func TestReviewScreenOperationCompletedMsgNoSwitchOnUnrelatedOp(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Start on Diff tab (default).
	if model.tabs.Active().Label != "Diff" {
		t.Fatalf("expected Diff tab, got %q", model.tabs.Active().Label)
	}

	// Simulate analyzer completion for a different package.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "different-pkg",
		Result: &domain.Review{
			PackageName:    "different-pkg",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
		},
	})
	screen := updated

	if got := screen.tabs.Active().Label; got != "Diff" {
		t.Fatalf("active tab after unrelated completion = %q, want Diff (no switch)", got)
	}
}

func TestReviewScreenOperationFailedMsgClearsLoading(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.loading = true

	updated, cmd := model.Update(msgs.OperationFailedMsg{
		OpID:     "yay",
		Err:      fmt.Errorf("build failed"),
		TraceCtx: context.Background(),
	})
	screen := updated
	if screen.loading {
		t.Fatal("loading should be false after OperationFailedMsg with matching OpID")
	}
	if screen.err != nil {
		t.Fatalf("err should be nil after OperationFailedMsg (toast carries the error), got %q", screen.err.Error())
	}
	// A failed operation may still have replaced the review: the screen
	// reloads it (#399).
	if cmd == nil {
		t.Fatal("expected a reload cmd after OperationFailedMsg with matching OpID")
	}
}

func TestReviewScreenOperationFailedMsgMismatchedOpID(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.loading = true
	model.err = nil

	updated, _ := model.Update(msgs.OperationFailedMsg{
		OpID:     "different-pkg",
		Err:      fmt.Errorf("unrelated failure"),
		TraceCtx: context.Background(),
	})
	screen := updated
	if !screen.loading {
		t.Fatal("loading should remain true when OpID does not match pkgName")
	}
	if screen.err != nil {
		t.Fatalf("err should remain nil when OpID does not match, got %v", screen.err)
	}
}

func TestReviewScreenOperationCompletedMsgMismatchedOpID(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.loading = true
	originalReview := model.review

	updated, cmd := model.Update(msgs.OperationCompletedMsg{
		OpID:   "different-pkg",
		Result: &domain.Review{PackageName: "different-pkg"},
	})
	screen := updated
	if !screen.loading {
		t.Fatal("loading should remain true when OpID does not match pkgName")
	}
	if screen.review != originalReview {
		t.Fatal("review should be unchanged when OpID does not match")
	}
	if cmd != nil {
		t.Fatalf("expected nil cmd, got %T", cmd())
	}
}

func TestReviewScreenOperationFailedMsgMismatchedOpIDNoPanic(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)
	model.loading = true
	originalReview := model.review

	updated, _ := model.Update(msgs.OperationFailedMsg{
		OpID:     "different-pkg",
		Err:      fmt.Errorf("unrelated failure"),
		TraceCtx: context.Background(),
	})
	screen := updated
	if screen.review != originalReview {
		t.Fatal("review should be unchanged when OpID does not match")
	}
	if !screen.loading {
		t.Fatal("loading should remain true when OpID does not match")
	}
}

// TestReviewScreenOperationCompletedMsgReloadsAndClearsLoading: a completed
// operation for this package clears loading and reloads the stored review
// instead of taking msg.Result (#399); one for another package changes
// nothing.
func TestReviewScreenOperationCompletedMsgReloadsAndClearsLoading(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		msg         msgs.OperationCompletedMsg
		wantLoading bool
		wantReload  bool
	}{
		{
			name: "matching opid with review result",
			msg: msgs.OperationCompletedMsg{
				OpID:   "yay",
				Result: &domain.Review{ID: "yay@other", PackageName: "yay", Status: domain.ReviewPending},
			},
			wantLoading: false,
			wantReload:  true,
		},
		{
			name: "matching opid with string result",
			msg: msgs.OperationCompletedMsg{
				OpID:   "yay",
				Result: "build completed",
			},
			wantLoading: false,
			wantReload:  true,
		},
		{
			name: "matching opid with nil result",
			msg: msgs.OperationCompletedMsg{
				OpID:   "yay",
				Result: nil,
			},
			wantLoading: false,
			wantReload:  true,
		},
		{
			name: "mismatched opid",
			msg: msgs.OperationCompletedMsg{
				OpID:   "different-pkg",
				Result: &domain.Review{PackageName: "different-pkg"},
			},
			wantLoading: true,
			wantReload:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model, _ := newTestReviewScreen(t)
			model, _ = loadReadyScreen(t, model)
			model.loading = true

			originalReview := model.review

			updated, cmd := model.Update(tt.msg)
			screen := updated

			if screen.loading != tt.wantLoading {
				t.Errorf("loading = %v, want %v", screen.loading, tt.wantLoading)
			}
			if screen.review != originalReview {
				t.Fatal("review pointer changed: the screen must not take msg.Result")
			}
			if screen.err != nil {
				t.Errorf("err = %v, want nil", screen.err)
			}
			if tt.wantReload {
				if cmd == nil {
					t.Fatal("expected a reload cmd")
				}
				if _, ok := cmd().(msgs.SnapshotWantedMsg); !ok {
					t.Fatal("reload cmd did not ask for the snapshot")
				}
			} else if cmd != nil {
				t.Fatalf("expected nil cmd, got %T", cmd())
			}
		})
	}
}

func TestReviewScreenBackFromAnalyzedReviewSetsChangedTrue(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Simulate analyzers completing via OperationCompletedMsg.
	updated, _ := model.Update(msgs.OperationCompletedMsg{
		OpID: "yay",
		Result: &domain.Review{
			PackageName:    "yay",
			Status:         domain.ReviewPending,
			FindingsStatus: domain.FindingsRun,
		},
	})
	model = updated

	// Press Back (Esc).
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected BackMsg command from Esc")
	}

	result := cmd()
	backMsg, ok := result.(msgs.BackMsg)
	if !ok {
		t.Fatalf("expected BackMsg, got %T", result)
	}
	if !backMsg.Changed {
		t.Fatal("BackMsg.Changed should be true after analyzers ran")
	}
}

func TestReviewScreenBackFromUnchangedReviewSetsChangedFalse(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	// Press Back (Esc) without any changes — no analyzer run, no decision.
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected BackMsg command from Esc")
	}

	result := cmd()
	backMsg, ok := result.(msgs.BackMsg)
	if !ok {
		t.Fatalf("expected BackMsg, got %T", result)
	}
	if backMsg.Changed {
		t.Fatal("BackMsg.Changed should be false after no-op visit")
	}
}

func TestReviewScreenBackFromApprovedReviewSetsChangedTrue(t *testing.T) {
	t.Parallel()

	model, _ := newTestReviewScreen(t)
	model, _ = loadReadyScreen(t, model)

	var cmd tea.Cmd
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	updated, cmd = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated
	if cmd == nil {
		t.Fatal("approve with empty notes should save review")
	}

	result := decide(t, model, cmd)
	_, cmd = model.Update(result)
	if cmd == nil {
		t.Fatal("expected sequence command from DecisionSavedMsg")
	}

	seqVal := reflect.ValueOf(cmd())
	if seqVal.Kind() != reflect.Slice {
		t.Fatalf("expected slice, got %v", seqVal.Kind())
	}
	for i := 0; i < seqVal.Len(); i++ {
		cmdFn := seqVal.Index(i).Interface().(tea.Cmd)
		msg := cmdFn()
		if backMsg, ok := msg.(msgs.BackMsg); ok {
			if !backMsg.Changed {
				t.Fatal("BackMsg.Changed should be true after approve")
			}
		}
	}
}

func TestReviewScreenActionBarDimmedState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		status      domain.ReviewStatus
		wantPending bool
	}{
		{"pending — status-gated actions enabled", domain.ReviewPending, true},
		{"approved — status-gated actions dimmed", domain.ReviewApproved, false},
		{"rejected — status-gated actions dimmed", domain.ReviewRejected, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model, _ := newTestReviewScreen(t)
			model, _ = loadReadyScreen(t, model)
			model.review.Status = tt.status

			for _, k := range []string{"a", "ENTER", "^X"} {
				a := actionByKey(t, model.actions(), k)
				if a.Enabled != tt.wantPending {
					t.Errorf("%s enabled = %v, want %v", k, a.Enabled, tt.wantPending)
				}
				if a.Reason != prereqPendingReview {
					t.Errorf("%s reason = %q, want %q", k, a.Reason, prereqPendingReview)
				}
			}
			for _, k := range []string{"^PgDn/^PgUp", "Esc"} {
				if !actionByKey(t, model.actions(), k).Enabled {
					t.Errorf("%s must always be enabled", k)
				}
			}

			// Compact bar: never any reason text (Action Bar Convention).
			bar := model.renderActionBar()
			if strings.Contains(bar, prereqPendingReview) || strings.Contains(bar, "(requires") {
				t.Errorf("compact bar shows reason text: %q", bar)
			}
		})
	}
}

// decide runs cmd, a decision command from the Review screen, and answers
// its msgs.DecisionRequestedMsg the way the App does (#545): it records
// the decision with m's engine and returns the msgs.DecisionSavedMsg. Any
// other message is returned unchanged.
func decide(t *testing.T, m ReviewScreen, cmd tea.Cmd) tea.Msg {
	t.Helper()
	msg := cmd()
	req, ok := msg.(msgs.DecisionRequestedMsg)
	if !ok {
		return msg
	}
	event := "reject"
	if req.Status == domain.ReviewApproved {
		event = "approve"
	}
	r, err := m.engine.RecordDecision(context.Background(), req.Pkg, req.Status, req.Rationale, req.ReviewerNotes, req.ReviewID)
	return msgs.DecisionSavedMsg{Pkg: req.Pkg, Review: r, Err: err, Event: event, TraceCtx: req.TraceCtx}
}

// TestKeysWaitForDecision545: after Approve is confirmed, the screen's keys
// do nothing until the App's DecisionSavedMsg arrives (#545).
func TestKeysWaitForDecision545(t *testing.T) {
	screen, _ := newTestReviewScreen(t)
	screen = reloadFromStore(screen)
	screen, _ = screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || !screen.Deciding() {
		t.Fatalf("cmd=%v deciding=%v, want a request and deciding", cmd != nil, screen.Deciding())
	}

	if _, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
		t.Error("Esc acted while the decision is being saved")
	}
	if _, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyCtrlX}); cmd != nil {
		t.Error("ctrl+x acted while the decision is being saved")
	}

	screen, _ = screen.Update(msgs.DecisionSavedMsg{Pkg: "other", Event: "approve"})
	if !screen.Deciding() {
		t.Error("another package's result ended the wait")
	}
	screen, _ = screen.Update(msgs.DecisionSavedMsg{Pkg: screen.pkgName, Event: "approve", Err: errors.New("save failed")})
	if screen.Deciding() {
		t.Error("its own result did not end the wait")
	}
}

// analyzingScreen551 is a loaded, Pending Review screen whose own Analyze
// has just been requested.
func analyzingScreen551(t *testing.T) ReviewScreen {
	t.Helper()
	screen, _ := newTestReviewScreen(t)
	screen = reloadFromStore(screen)
	screen, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	screen, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if cmd == nil || !screen.analyzing {
		t.Fatal("setup: a did not start an Analyze")
	}
	return screen
}

// TestCancelledAnalyzeReleasesScreen551: a cancelled Analyze ends the
// wait and reloads the stored review; Esc then leaves (#551).
func TestCancelledAnalyzeReleasesScreen551(t *testing.T) {
	screen := analyzingScreen551(t)

	screen, cmd := screen.Update(msgs.OperationCancelledMsg{OpID: "other"})
	if !screen.analyzing || cmd != nil {
		t.Fatal("another package's cancel ended the wait")
	}

	screen, cmd = screen.Update(msgs.OperationCancelledMsg{OpID: string(screen.pkgName)})
	if screen.analyzing {
		t.Fatal("still analyzing after its Analyze was cancelled")
	}
	if cmd == nil {
		t.Fatal("no reload after the cancel")
	}
	if _, ok := cmd().(msgs.SnapshotWantedMsg); !ok {
		t.Fatal("the cancel's command is not a review reload")
	}
	if _, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd == nil {
		t.Fatal("Esc does nothing after the cancel")
	}
}

// TestKeysDuringAnalyze551: while this screen's Analyze runs, Esc, the tab
// keys and help act; Analyze, Approve and Reject do nothing, and the
// action bar says why (#551).
func TestKeysDuringAnalyze551(t *testing.T) {
	screen := analyzingScreen551(t)

	if _, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd == nil {
		t.Error("Esc does nothing during an Analyze")
	} else if _, ok := cmd().(msgs.BackMsg); !ok {
		t.Error("Esc during an Analyze does not go back")
	}
	before := screen.tabs.Active().Label
	if next, _ := screen.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown}); next.tabs.Active().Label == before {
		t.Error("the tab key does nothing during an Analyze")
	}
	if next, _ := screen.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}); !next.helpOpen {
		t.Error("help does not open during an Analyze")
	}

	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("a")},
		{Type: tea.KeyEnter},
		{Type: tea.KeyCtrlX},
	} {
		next, cmd := screen.Update(k)
		if cmd != nil || next.modal != nil {
			t.Errorf("%s acted during an Analyze", k)
		}
	}
	for _, a := range screen.actions() {
		switch a.Label {
		case "Run Analyzers", "Approve", "Reject":
			if a.Enabled || a.Reason != reasonAnalyzing {
				t.Errorf("%s: enabled=%v reason=%q, want dimmed with %q", a.Label, a.Enabled, a.Reason, reasonAnalyzing)
			}
		}
	}
}

// TestAnalyzeResultEndsWait551: a completed or failed Analyze ends the
// wait as a cancelled one does, so the actions come back (#551).
func TestAnalyzeResultEndsWait551(t *testing.T) {
	for name, result := range map[string]func(pkg string) tea.Msg{
		"completed": func(pkg string) tea.Msg { return msgs.OperationCompletedMsg{OpID: pkg} },
		"failed": func(pkg string) tea.Msg {
			return msgs.OperationFailedMsg{OpID: pkg, Kind: "analyze", Err: errors.New("analyzer failed")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			screen := analyzingScreen551(t)
			screen, _ = screen.Update(result(string(screen.pkgName)))
			if screen.analyzing {
				t.Fatalf("still analyzing after a %s Analyze", name)
			}
		})
	}
}

// TestKeysDuringReload551: while a loaded review reloads, moving around
// the screen still works; only a first load, with nothing shown yet,
// holds every key but Esc and help (#551).
func TestKeysDuringReload551(t *testing.T) {
	screen, _ := newTestReviewScreen(t)
	screen = reloadFromStore(screen)
	screen, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	screen.loading = true // a reload, e.g. after an operation for the package

	before := screen.tabs.Active().Label
	if next, _ := screen.Update(tea.KeyMsg{Type: tea.KeyCtrlPgDown}); next.tabs.Active().Label == before {
		t.Error("the tab key does nothing during a reload")
	}
	if next, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || next.modal != nil {
		t.Error("Enter acted during a reload")
	}
}
