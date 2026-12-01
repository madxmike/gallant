package strandsdecider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/rules"
)

func noEnv(string) string { return "" }

var errNoConfig = errors.New("no configuration")

func TestBuildLoadsAWSConfigOnlyWhenItNeedsIt(t *testing.T) {
	loads := 0
	env := awsEnv{load: func(context.Context) (aws.Config, error) {
		loads++
		return aws.Config{}, errNoConfig
	}}

	if _, err := build(context.Background(), Target{kind: KindHTTP, url: "http://127.0.0.1:1"}, noEnv, env, "m"); err != nil {
		t.Fatalf("build(local) error = %v, want none", err)
	}
	if loads != 0 {
		t.Errorf("a local target loaded the AWS configuration %d times, want 0", loads)
	}

	if _, err := build(context.Background(), Target{kind: KindSageMaker, name: "ep"}, noEnv, env, "m"); !errors.Is(err, errNoConfig) {
		t.Fatalf("build(sagemaker) error = %v, want the configuration failure", err)
	}
	if loads != 1 {
		t.Errorf("AWS configuration loaded %d times, want 1", loads)
	}
}

func TestAWSTargetsDoNotClaimDiscovery(t *testing.T) {
	env := awsEnv{load: func(context.Context) (aws.Config, error) { return testConfig(""), nil }}

	tests := map[string]Target{
		"sagemaker": {kind: KindSageMaker, name: "ep"},
		"lambda":    {kind: KindLambda, name: "fn"},
	}
	for name, target := range tests {
		m, err := build(context.Background(), target, noEnv, env, "m")
		if err != nil {
			t.Fatalf("build(%s) error = %v", name, err)
		}
		if _, ok := m.(eval.Lister); ok {
			t.Errorf("build(%s) reports a model set, but only an HTTP deployment can answer /health", name)
		}
	}
}

func TestSignedHTTPTargetAnswersFindings(t *testing.T) {
	srv := signedServer(t, `{"answers":{"q0":{"type":"noul","noul":0.93}}}`)
	env := awsEnv{
		load:   func(context.Context) (aws.Config, error) { return testConfig(""), nil },
		now:    testClock,
		client: srv.Client(),
	}
	target := Target{kind: KindSignedHTTP, url: srv.URL, service: "lambda", region: testRegion}

	m, err := build(context.Background(), target, noEnv, env, "m")
	if err != nil {
		t.Fatalf("build() error = %v", err)
	}

	rs := []rules.Rule{{Path: "comment.md", Type: rules.TypeNoul, Body: "Does the comment repeat the code?"}}
	findings, err := m.Evaluate(context.Background(), strings.NewReader("package main"), rs)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if len(findings) != 1 {
		t.Fatalf("Evaluate() = %d findings, want 1", len(findings))
	}
	if got := findings[0].Outcomes[0]; got.Result != "fail" || got.Confidence != 0.93 {
		t.Errorf("most likely outcome = %+v, want fail at 0.93", got)
	}
}

func TestSignedHTTPTargetDiscoversTheServedCheckpoint(t *testing.T) {
	srv := signedServer(t, `{"answers":{}}`)
	env := awsEnv{
		load:   func(context.Context) (aws.Config, error) { return testConfig(""), nil },
		now:    testClock,
		client: srv.Client(),
	}
	target := Target{kind: KindSignedHTTP, url: srv.URL, service: "lambda", region: testRegion}

	m, err := build(context.Background(), target, noEnv, env, "m")
	if err != nil {
		t.Fatalf("build() error = %v", err)
	}
	lister, ok := m.(eval.Lister)
	if !ok {
		t.Fatal("a signed HTTP deployment answers /health, so it must be an eval.Lister")
	}
	names, err := lister.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if want := "strands-decider-E4B-gemma4-v2-2611"; len(names) != 1 || names[0] != want {
		t.Errorf("List() = %v, want [%s]", names, want)
	}
}

func TestSignedHTTPTargetNeedsARegion(t *testing.T) {
	env := awsEnv{load: func(context.Context) (aws.Config, error) {
		return aws.Config{Credentials: testConfig("").Credentials}, nil
	}}
	target := Target{kind: KindSignedHTTP, url: "https://decider.internal", service: "lambda"}

	_, err := build(context.Background(), target, noEnv, env, "m")
	if err == nil || !strings.Contains(err.Error(), "no AWS region") {
		t.Fatalf("build() error = %v, want one naming the missing region", err)
	}
}

func TestSignedHTTPTargetDefaultsTheService(t *testing.T) {
	srv := signedServer(t, `{"answers":{}}`)
	env := awsEnv{
		load:   func(context.Context) (aws.Config, error) { return testConfig(""), nil },
		now:    testClock,
		client: srv.Client(),
	}
	target := Target{kind: KindSignedHTTP, url: srv.URL, region: testRegion}
	getenv := func(key string) string {
		if key == envService {
			return "lambda"
		}
		return ""
	}

	m, err := build(context.Background(), target, getenv, env, "m")
	if err != nil {
		t.Fatalf("build() error = %v", err)
	}
	if _, err := m.Evaluate(context.Background(), strings.NewReader("x"), nil); err != nil {
		t.Fatalf("Evaluate() error = %v, want the service from STRANDS_DECIDER_AWS_SERVICE: %v", err, err)
	}
}
