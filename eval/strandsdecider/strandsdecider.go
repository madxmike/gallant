// Package strandsdecider provides an eval.Model backed by a Strands Decider
// deployment: the local server `strands-decider serve` starts, a SageMaker
// real-time endpoint, a Lambda function, or any IAM-guarded HTTP endpoint
// answering the System One contract.
package strandsdecider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/rules"
)

// defaultHost is where strands-decider serve listens when STRANDS_DECIDER_HOST
// is unset.
const defaultHost = "http://127.0.0.1:8000"

// defaultModel names the checkpoint a deployment is assumed to serve. A
// deployment answers as whatever checkpoint it loaded and reports that name from
// /health, so this is a label rather than a request.
const defaultModel = "strands-decider-E4B-gemma4-v2-2611"

// Model evaluates against a Strands Decider deployment.
type Model struct {
	client eval.Model

	// mu serialises evaluations. A deployment serves one request at a time (a
	// single worker owns the accelerator, and the local server faults on
	// concurrent inference), so requests must not overlap however many files
	// gallant evaluates at once.
	mu sync.Mutex
}

func newModel(client eval.Model) *Model { return &Model{client: client} }

// Evaluate implements eval.Model. It serialises requests to the deployment.
func (m *Model) Evaluate(ctx context.Context, r io.Reader, rs []rules.Rule) ([]eval.Finding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.client.Evaluate(ctx, r, rs)
}

// discoverable is a Model whose deployment reports the checkpoint it serves. A
// transport with no way to ask is not one, so it does not claim a model set it
// cannot read.
type discoverable struct {
	*Model
	health func(context.Context) (string, error)
}

// List implements eval.Lister. A deployment serves exactly one checkpoint, named
// by /health, so the set has at most one member.
func (d discoverable) List(ctx context.Context) ([]string, error) {
	name, err := d.health(ctx)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, nil
	}
	return []string{name}, nil
}

// New returns the model the deployment named by host serves, where host is a
// STRANDS_DECIDER_HOST value: a local or self-hosted HTTP server, or an AWS
// deployment reached through the SDK. name is the checkpoint, which a deployment
// reports for itself.
func New(host, name string) (eval.Model, error) {
	target, err := ParseTarget(host)
	if err != nil {
		return nil, err
	}
	return build(context.Background(), target, os.Getenv, awsEnv{}, name)
}

func init() {
	eval.Register(eval.Provider{
		Name:      "strands-decider",
		URLEnvVar: "STRANDS_DECIDER_HOST",
		Default:   defaultModel,
		// A deployment answers as the checkpoint it was started with, whatever
		// name a request carries.
		ModelAdvisory: true,
		New: func(_, host, model string) (eval.Model, error) {
			return New(host, model)
		},
	})
}

// discovery bounds the startup health check so an unreachable or slow
// deployment does not stall gallant.
var discovery = &http.Client{Timeout: 5 * time.Second}

// unsignedHealth reads the served checkpoint from GET /health on a server that
// takes unauthenticated requests.
func unsignedHealth(base string) func(context.Context) (string, error) {
	u := base + "/health"
	return func(ctx context.Context) (string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		resp, err := discovery.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		return servedModel(u, resp)
	}
}

// servedModel reads the checkpoint name out of a /health answer.
func servedModel(u string, resp *http.Response) (string, error) {
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("strands-decider: %s: %s", u, resp.Status)
	}

	var h struct {
		Model string `json:"model"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		return "", fmt.Errorf("strands-decider: %s: %w", u, err)
	}
	return h.Model, nil
}
