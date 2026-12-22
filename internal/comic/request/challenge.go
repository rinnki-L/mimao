package request

import (
	"context"
	"net/http"
	"strings"
)

// ChallengeKind identifies the browser verification a site requires.
type ChallengeKind string

const (
	ChallengeNone       ChallengeKind = ""
	ChallengeCloudflare ChallengeKind = "cloudflare"
	ChallengeGatekeeper ChallengeKind = "gatekeeper"
)

// Challenge describes a detected browser gate.
type Challenge struct {
	URL  string
	Kind ChallengeKind
}

// ChallengePass is the result of a solved challenge. WebView-based solving is
// outside this batch; callers can inject any implementation via WebClient.Challenge.
type ChallengePass struct {
	Cookies    map[string]string
	UserAgent  string
	Body       []byte
	Header     http.Header
	URL        string
	StatusCode int
}

// ChallengeSolver is the injectable hook for browser challenge handling.
type ChallengeSolver interface {
	Solve(ctx context.Context, ch Challenge) (*ChallengePass, error)
}

// ChallengeSolverFunc adapts a function to ChallengeSolver.
type ChallengeSolverFunc func(ctx context.Context, ch Challenge) (*ChallengePass, error)

func (f ChallengeSolverFunc) Solve(ctx context.Context, ch Challenge) (*ChallengePass, error) {
	return f(ctx, ch)
}

// DetectChallenge mirrors the Flutter client's detectComicChallenge: a 403 with
// Cloudflare or gatekeeper markers.
func DetectChallenge(resp *Response) ChallengeKind {
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		return ChallengeNone
	}
	header := func(name string) string {
		for k, v := range resp.Header {
			if strings.EqualFold(k, name) {
				return strings.Join(v, ", ")
			}
		}
		return ""
	}
	cf := strings.ToLower(header("cf-mitigated"))
	if strings.Contains(cf, "challenge") {
		return ChallengeCloudflare
	}
	server := strings.ToLower(header("server"))
	body := resp.Text()
	if strings.Contains(server, "cloudflare") &&
		(strings.Contains(body, "Just a moment") ||
			strings.Contains(body, "_cf_chl_opt") ||
			strings.Contains(body, "challenge-platform")) {
		return ChallengeCloudflare
	}
	if strings.Contains(body, "__gatekeeper_challenge") ||
		(strings.Contains(body, "challenge_required") && strings.Contains(body, "challenge_url")) {
		return ChallengeGatekeeper
	}
	return ChallengeNone
}
