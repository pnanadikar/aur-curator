// Package aurinfo talks to the AUR: the RPC info request for versions
// and package metadata, and the AUR check that tells, for every curated
// package, whether the AUR has a commit the user has not reviewed
// (workflow.md § AUR Version Check). It also reads a PKGBUILD's version
// string at a commit (ExtractFullVersion, VersionAt).
package aurinfo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/git"
	"github.com/pramod/aur-curator/internal/sanitize"
	"github.com/pramod/aur-curator/internal/trace"
)

// Sentinel errors.
var (
	ErrAURClientUnreachable = errors.New("aur: client unreachable")
	ErrAURPackageNotFound   = errors.New("aur: package not found")
)

// ScalarRe matches plain PKGBUILD scalar assignments (epoch, pkgver,
// pkgrel). Reuses the pattern from internal/analyzer/pkgbuild.go:358
// against raw file lines — no diff-prefix stripping needed.
var ScalarRe = regexp.MustCompile(`^\s*(epoch|pkgver|pkgrel)\s*=\s*(.+?)\s*$`)

// VersionPair is the AUR check's result for one package (workflow.md
// § AUR Version Check, Results). Whether it is stale is decided by the
// commits (#442); the versions are shown only.
type VersionPair struct {
	Pkg domain.PackageName
	// AURVersion is the version string the AUR request reports, or "" if
	// the package was not in its response (AURUnknown).
	AURVersion string
	// AURUnknown is true when the AUR request does not know the package:
	// deleted, renamed, or never there ("Not on the AUR"). Its git
	// repository may outlive it, so its commit is not asked. Never
	// treated as up to date.
	AURUnknown bool
	// ReviewedCommit is the commit the current review covers
	// (Review.UpstreamCommit), "" when ReviewErr is set.
	ReviewedCommit string
	// ReviewErr says why there is no reviewed commit to compare: no
	// review, the review cannot be read, or it names no commit ("No
	// reviewed commit"). The AUR commit is then not asked.
	ReviewErr error
	// AURCommit is the commit the AUR's master points at
	// (git.Provider.UpstreamHead), "" when not asked or AURCommitErr is
	// set.
	AURCommit string
	// AURCommitErr says why the AUR commit could not be read: timeout,
	// network, no master ("AUR check failed"). Never up to date.
	AURCommitErr error
	// LocalVersion is the version string at the reviewed commit, shown
	// only; "" when LocalErr is set.
	LocalVersion string
	// LocalErr says why LocalVersion is unknown (#402), nil when it is
	// known. It does not stop the check.
	LocalErr error
	// AURStale reports whether the AUR commit differs from the reviewed
	// commit, both known: a Fetch would bring it. A different commit is
	// a later one, the AUR refusing history rewrites from ordinary users
	// (workflow.md § Comparison). False whenever either is unknown.
	AURStale bool
}

// SameVersion reports whether both versions are known and the same
// (ignoring case); an unknown local version is "". For a stale package it
// means the AUR's new commit left the version string alone, so it is
// shown by its commits, not its version (workflow.md § Comparison, #442).
func (p VersionPair) SameVersion() bool {
	differ, unknown := CompareVersions(p.AURVersion, p.LocalVersion)
	return !unknown && !differ
}

// WithReviewed returns p for a review that now covers commit, with the
// version at it (version is "" and versionErr says why when it is
// unknown): a Fetch, or any later load of the review, after the check
// (#615). The AUR's side is the check's, so the result is what a new
// check would give unless the AUR has moved since. When the check had no
// reviewed commit (ReviewErr), it did not ask the AUR's commit, so there
// is nothing to compare and p is returned unchanged.
func (p VersionPair) WithReviewed(commit, version string, versionErr error) VersionPair {
	if p.ReviewErr != nil {
		return p
	}
	p.ReviewedCommit = commit
	p.LocalVersion = version
	p.LocalErr = versionErr
	p.AURStale = stale(p.AURCommit, commit)
	return p
}

// stale reports whether the AUR commit, when known, differs from the
// reviewed commit (workflow.md § Comparison, #442). aur is "" when it was
// not asked or could not be read.
func stale(aur, reviewed string) bool {
	return aur != "" && aur != reviewed
}

// CheckResult bundles the bulk check output and any transient error.
// When Err is non-nil the AUR request failed and all packages should be
// treated as unknown.
type CheckResult struct {
	Pairs []VersionPair
	Err   error
}

// Doer abstracts http.Client.Do for testability.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// RemoteHeadResolver returns the commit the AUR's master points at for a
// package, asking the AUR remote without fetching
// (git.Provider.UpstreamHead).
type RemoteHeadResolver func(ctx context.Context, pkg domain.PackageName) (string, error)

// How BulkCheck asks the AUR commits (workflow.md § AUR Commit, #442).
// Measured on 7 packages: about 1 s each; 2.4 s for all of them 4 at a
// time, and 8 at a time no faster.
const (
	// remoteHeadConcurrency is how many UpstreamHead calls run at once.
	remoteHeadConcurrency = 4
	// remoteHeadTimeout caps each UpstreamHead call, like the AUR
	// request's 15 s (a shorter deadline on the caller's context still
	// wins).
	remoteHeadTimeout = 15 * time.Second
)

// ErrNoRemoteHeadResolver is the AUR commit's error when the Client was
// made without a RemoteHeadResolver (Lookup's clients need none).
var ErrNoRemoteHeadResolver = errors.New("aur: no AUR commit check configured")

// Client performs bulk AUR RPC info lookups.
type Client struct {
	baseURL      string
	timeout      time.Duration
	client       Doer
	resolveLocal LocalResolver
	remoteHead   RemoteHeadResolver
}

// NewClient creates a bulk check client. baseURL is typically
// "https://aur.archlinux.org/rpc/". timeout caps each AUR RPC request
// made by FetchAURVersions (a shorter deadline on the caller's context
// still wins; 0 means no cap of its own).
// resolveLocal resolves each package's reviewed commit and its version
// using git-committed content per workflow.md § Local Version —
// Git-Committed, Not Working Tree; remoteHead asks each package's AUR
// commit (#442). Both are used by BulkCheck only, and may be nil for a
// client that only calls Lookup.
func NewClient(baseURL string, timeout time.Duration, resolveLocal LocalResolver, remoteHead RemoteHeadResolver) *Client {
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		timeout:      timeout,
		client:       http.DefaultClient,
		resolveLocal: resolveLocal,
		remoteHead:   remoteHead,
	}
}

// BulkCheck checks every given package against the AUR (workflow.md
// § AUR Version Check): one RPC v5 "info" request for all of them, then
// each package's reviewed commit and local version, then each one's AUR
// commit, asked at most remoteHeadConcurrency at a time, each under
// remoteHeadTimeout. A package is stale when its AUR commit differs from
// its reviewed commit (#442). A failed request is CheckResult.Err, and no
// package is checked further.
func (c *Client) BulkCheck(ctx context.Context, pkgs []domain.PackageName) CheckResult {
	if len(pkgs) == 0 {
		return CheckResult{}
	}

	aurVersions, err := c.FetchAURVersions(ctx, pkgs)
	if err != nil {
		return CheckResult{Err: err}
	}

	pairs := make([]VersionPair, 0, len(pkgs))
	for _, pkg := range pkgs {
		pair := VersionPair{Pkg: pkg}

		aurVer, found := aurVersions[pkg]
		if found {
			pair.AURVersion = aurVer
		} else {
			pair.AURUnknown = true
		}

		local, reviewErr := c.resolveLocal(trace.WithPackage(ctx, pkg), pkg) // #605
		pair.ReviewErr = reviewErr
		pair.ReviewedCommit = local.Commit
		pair.LocalVersion = local.Version
		pair.LocalErr = local.VersionErr

		pairs = append(pairs, pair)
	}

	c.askAURCommits(ctx, pairs)
	for i := range pairs {
		// AURCommit is "" when it was not asked (not on the AUR, no
		// reviewed commit) or could not be read.
		p := &pairs[i]
		p.AURStale = stale(p.AURCommit, p.ReviewedCommit)
	}

	return CheckResult{Pairs: pairs}
}

// askAURCommits sets AURCommit or AURCommitErr on every pair that is on
// the AUR and has a reviewed commit, asking at most
// remoteHeadConcurrency at a time, each call under remoteHeadTimeout.
// Each goroutine writes only its own pair; all have finished when it
// returns.
func (c *Client) askAURCommits(ctx context.Context, pairs []VersionPair) {
	sem := make(chan struct{}, remoteHeadConcurrency)
	var wg sync.WaitGroup
	for i := range pairs {
		p := &pairs[i]
		if p.AURUnknown || p.ReviewErr != nil {
			continue
		}
		if c.remoteHead == nil {
			p.AURCommitErr = ErrNoRemoteHeadResolver
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rctx, cancel := git.WithTimeout(ctx, remoteHeadTimeout)
			defer cancel()
			p.AURCommit, p.AURCommitErr = c.remoteHead(trace.WithPackage(rctx, p.Pkg), p.Pkg) // #605
		}()
	}
	wg.Wait()
}

// FetchAURVersions performs the HTTP round-trip to the AUR RPC endpoint
// and returns a map of package name to AUR version string. Packages not
// found in the AUR response are absent from the map. Returns an error
// only when the HTTP call itself fails (network, HTTP error code, or
// malformed response). The whole round-trip, including reading the body,
// runs under the client's timeout (see NewClient).
func (c *Client) FetchAURVersions(ctx context.Context, pkgs []domain.PackageName) (map[domain.PackageName]string, error) {
	results, err := c.fetchResults(ctx, "FetchAURVersions", pkgs)
	if err != nil {
		return nil, err
	}

	aurMap := make(map[string]string, len(results))
	for _, r := range results {
		aurMap[r.Name] = r.Version
	}

	result := make(map[domain.PackageName]string, len(pkgs))
	for _, pkg := range pkgs {
		if ver, found := aurMap[string(pkg)]; found {
			result[pkg] = ver
		}
	}

	return result, nil
}

// Record is what the AUR reports about one package's ownership and
// standing (domain.md § AUR Record, #495).
type Record struct {
	// Maintainer is the maintainer's AUR user name, "" when Orphaned.
	Maintainer string
	// Orphaned is true when the AUR reports no maintainer (null).
	Orphaned bool
	// CoMaintainers are the co-maintainers' user names, sorted; nil
	// when there are none (the AUR leaves the key out).
	CoMaintainers []string
	// Submitter is the user who first submitted the package.
	Submitter string
	// FirstSubmitted is when the package was first submitted; zero if
	// the AUR did not say.
	FirstSubmitted time.Time
	// NumVotes and Popularity are the AUR's vote count and popularity.
	NumVotes   int
	Popularity float64
}

// Lookup reads one package's Record with a single RPC info request,
// under the client's timeout (see NewClient). It returns an error
// wrapping ErrAURPackageNotFound when the AUR has no package of that
// name, and one wrapping ErrAURClientUnreachable when the request fails
// (network, HTTP error code, malformed response, timeout). An orphaned
// package is a Record with Orphaned set, never an error.
func (c *Client) Lookup(ctx context.Context, pkg domain.PackageName) (Record, error) {
	results, err := c.fetchResults(ctx, "Lookup", []domain.PackageName{pkg})
	if err != nil {
		return Record{}, err
	}

	for _, r := range results {
		if r.Name != string(pkg) {
			continue
		}
		rec := Record{
			Orphaned:   r.Maintainer == nil,
			Submitter:  r.Submitter,
			NumVotes:   r.NumVotes,
			Popularity: r.Popularity,
		}
		if r.Maintainer != nil {
			rec.Maintainer = *r.Maintainer
		}
		if len(r.CoMaintainers) > 0 {
			rec.CoMaintainers = slices.Clone(r.CoMaintainers)
			slices.Sort(rec.CoMaintainers)
		}
		if r.FirstSubmitted > 0 {
			rec.FirstSubmitted = time.Unix(r.FirstSubmitted, 0).UTC()
		}
		return rec, nil
	}

	return Record{}, fmt.Errorf("%w: %s", ErrAURPackageNotFound, pkg)
}

// fetchResults performs one RPC v5 info request for pkgs and returns the
// decoded results. The whole round-trip, including reading the body, runs
// under the client's timeout. Every failure wraps ErrAURClientUnreachable.
// cmd names the caller in the trace.
func (c *Client) fetchResults(ctx context.Context, cmd string, pkgs []domain.PackageName) ([]aurResult, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	url := c.buildURL(pkgs)
	trace.Log(ctx, "aurinfo", "cmd", cmd, "url", url, "pkgCount", len(pkgs))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %w", ErrAURClientUnreachable, err)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAURClientUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %w", ErrAURClientUnreachable, err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: HTTP %d", ErrAURClientUnreachable, resp.StatusCode)
	}

	var rpcResponse aurRPCResponse
	if err := json.Unmarshal(body, &rpcResponse); err != nil {
		return nil, fmt.Errorf("%w: decode response: %w", ErrAURClientUnreachable, err)
	}

	return rpcResponse.Results, nil
}

// CompareVersions compares an AUR-reported version against a locally
// parsed version. It returns (stale, unknown) where:
//
// stale is true when both versions are known and not equal (case-insensitive).
// unknown is true when either side has no version string (empty).
//
// CompareVersions has no I/O — it operates only on already-known version
// strings. It is intended for use by callers that have already performed
// their own AUR fetch and local PKGBUILD parsing.
func CompareVersions(aurVersion, localVersion string) (stale, unknown bool) {
	if aurVersion == "" || localVersion == "" {
		return false, true
	}
	return !strings.EqualFold(localVersion, aurVersion), false
}

// buildURL constructs the bulk AUR RPC info URL with arg[]= parameters.
func (c *Client) buildURL(pkgs []domain.PackageName) string {
	var sb strings.Builder
	sb.WriteString(c.baseURL)
	sb.WriteString("?v=5&type=info")
	for _, pkg := range pkgs {
		sb.WriteString("&arg[]=")
		sb.WriteString(string(pkg))
	}
	return sb.String()
}

// ExtractScalar scans raw text and returns the first scalar value for
// the given name matched by ScalarRe. Returns ("", true) when no match
// is found, when the value is computed rather than assigned (it contains
// a $ or ` expansion, #433). A pkgver() function does not make pkgver
// unknown: the plain assignment is read as for any other package, as the
// AUR does (workflow.md § Local Version, VCS packages, #434).
//
// ExtractScalar is exported so callers (e.g. the update command) can
// parse PKGBUILD content retrieved via git.FileAtCommit without
// duplicating the regex logic.
func ExtractScalar(raw string, name string) (string, bool) {
	val, found, computed := scanScalar(raw, name)
	if !found || computed {
		return "", true
	}
	return val, false
}

// scanScalar finds the first assignment to name. found is false when
// there is none; computed is true when its value is an expansion rather
// than a literal.
func scanScalar(raw string, name string) (val string, found, computed bool) {
	for _, line := range strings.Split(raw, "\n") {
		m := ScalarRe.FindStringSubmatch(line)
		if m == nil || m[1] != name {
			continue
		}
		v := m[2]
		// A $ or ` means the value is computed by the shell (a variable,
		// ${...}, $(...), or the scalar itself), which aur-curator does
		// not evaluate. None of epoch, pkgver or pkgrel can contain these
		// characters literally.
		//
		// A control, bidi or zero-width character makes the value not
		// readable too: printed on the Dashboard or in update's prompts
		// it would show something other than itself (#491). The diff
		// shows the line escaped.
		if strings.ContainsAny(v, "$`") || sanitize.HasHidden(v) {
			return "", true, true
		}
		return stripPKGBUILDQuotes(v), true, false
	}
	return "", false, false
}

// stripPKGBUILDQuotes removes a single matching pair of surrounding
// single or double quotes from a PKGBUILD scalar value, as a shell
// would when evaluating the assignment. A value with mismatched or
// absent quote characters is returned unchanged.
func stripPKGBUILDQuotes(val string) string {
	if len(val) < 2 {
		return val
	}
	first, last := val[0], val[len(val)-1]
	if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
		return val[1 : len(val)-1]
	}
	return val
}

// extractScalar is a private alias for ExtractScalar, kept for
// internal test compatibility.
func extractScalar(raw string, name string) (string, bool) {
	return ExtractScalar(raw, name)
}

// ExtractFullVersion returns the version as the AUR RPC "Version" field
// writes it: "[epoch:]pkgver-pkgrel", the epoch left out when absent or
// 0 (workflow.md § Local Version, #433). Returns ("", true) when pkgver
// or pkgrel is missing or computed, or when epoch is computed.
func ExtractFullVersion(raw string) (string, bool) {
	pkgver, verUnknown := ExtractScalar(raw, "pkgver")
	if verUnknown {
		return "", true
	}
	pkgrel, relUnknown := ExtractScalar(raw, "pkgrel")
	if relUnknown {
		return "", true
	}
	epoch, found, computed := scanScalar(raw, "epoch")
	if computed {
		return "", true
	}
	v := fmt.Sprintf("%s-%s", pkgver, pkgrel)
	if found && epoch != "" && epoch != "0" {
		v = epoch + ":" + v
	}
	return v, false
}

// aurRPCResponse mirrors the AUR RPC v5 "info" response structure.
type aurRPCResponse struct {
	ResultCount int         `json:"resultcount"`
	Type        string      `json:"type"`
	Version     int         `json:"version"`
	Results     []aurResult `json:"results"`
}

// aurResult is a single package entry in the AUR RPC response. In aurweb,
// Maintainer is always present and null when the package is orphaned;
// CoMaintainers is present only when there is at least one (#495).
type aurResult struct {
	Name           string   `json:"Name"`
	Version        string   `json:"Version"`
	Maintainer     *string  `json:"Maintainer"`
	CoMaintainers  []string `json:"CoMaintainers"`
	Submitter      string   `json:"Submitter"`
	FirstSubmitted int64    `json:"FirstSubmitted"`
	NumVotes       int      `json:"NumVotes"`
	Popularity     float64  `json:"Popularity"`
}
