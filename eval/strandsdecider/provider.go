package strandsdecider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/sagemakerruntime"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/eval/systemone"
)

const (
	envRegion  = "STRANDS_DECIDER_REGION"
	envProfile = "STRANDS_DECIDER_PROFILE"
	envService = "STRANDS_DECIDER_AWS_SERVICE"
)

const (
	jsonContentType = "application/json"

	// requestTimeout bounds one invocation. A warm decision takes under a second,
	// but a CPU Lambda needs tens of seconds on a long state and up to thirty to
	// start, so the local 30 second default would abandon real work.
	requestTimeout = 2 * time.Minute

	// retryMaxAttempts retries once, which covers a throttle without multiplying
	// the timeout above.
	retryMaxAttempts = 2

	// healthTimeout bounds the startup health check, which must not hold a run up
	// behind a deployment that is cold, unreachable or still warming up.
	healthTimeout = 5 * time.Second

	// defaultService signs an aws:// host whose name does not say its service.
	defaultService = "sagemaker"
)

var defaultClient = &http.Client{Timeout: requestTimeout}

// awsEnv is how a target that needs AWS obtains its configuration, clock and
// HTTP client. The zero value is the real thing; a test supplies its own, so no
// test reaches the credential chain.
type awsEnv struct {
	load   func(context.Context) (aws.Config, error)
	now    func() time.Time
	client *http.Client
}

func (e awsEnv) config(ctx context.Context) (aws.Config, error) {
	if e.load != nil {
		return e.load(ctx)
	}
	return loadConfig(ctx, os.Getenv)
}

func (e awsEnv) clock() func() time.Time {
	if e.now != nil {
		return e.now
	}
	return time.Now
}

func (e awsEnv) http() *http.Client {
	if e.client != nil {
		return e.client
	}
	return defaultClient
}

// loadConfig reads the SDK's default chain: environment, shared profile, SSO,
// instance and task roles. Nothing is stored by gallant, so a run on EC2, ECS or
// CodeBuild authenticates with the role it already has.
func loadConfig(ctx context.Context, getenv func(string) string) (aws.Config, error) {
	opts := []func(*config.LoadOptions) error{
		config.WithRetryMaxAttempts(retryMaxAttempts),
		config.WithHTTPClient(defaultClient),
	}
	if region := getenv(envRegion); region != "" {
		opts = append(opts, config.WithRegion(region))
	}
	if profile := getenv(envProfile); profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(profile))
	}
	return config.LoadDefaultConfig(ctx, opts...)
}

// build returns the model a target names. AWS configuration is loaded only for
// the targets that need it, so pointing gallant at a local server never touches
// the SDK's chain.
func build(ctx context.Context, t Target, getenv func(string) string, env awsEnv, name string) (eval.Model, error) {
	switch t.kind {
	case KindHTTP:
		return discoverable{Model: newModel(systemone.New(systemone.HTTP(t.url, ""), name)), health: unsignedHealth(t.url)}, nil

	case KindSageMaker:
		cfg, err := env.config(ctx)
		if err != nil {
			return nil, fmt.Errorf("strands-decider: sagemaker://%s: %w", t.name, err)
		}
		post := sageMakerPost(sagemakerruntime.NewFromConfig(cfg), t.name)
		return newModel(systemone.New(post, name)), nil

	case KindLambda:
		cfg, err := env.config(ctx)
		if err != nil {
			return nil, fmt.Errorf("strands-decider: lambda://%s: %w", t.name, err)
		}
		post := lambdaPost(lambda.NewFromConfig(cfg), t.name, t.qualifier)
		return newModel(systemone.New(post, name)), nil

	case KindSignedHTTP:
		cfg, err := env.config(ctx)
		if err != nil {
			return nil, fmt.Errorf("strands-decider: aws://%s: %w", t.url, err)
		}
		service := t.service
		if service == "" {
			service = getenv(envService)
		}
		if service == "" {
			service = defaultService
		}
		region := t.region
		if region == "" {
			region = cfg.Region
		}
		if region == "" {
			return nil, fmt.Errorf("strands-decider: aws://%s: no AWS region to sign for; set STRANDS_DECIDER_REGION or AWS_REGION", t.url)
		}
		post := signedPost(cfg, t.url+systemone.Endpoint, service, region, env.http(), env.clock())
		health := signedHealth(cfg, t.url, service, region, env.http(), env.clock())
		return discoverable{Model: newModel(systemone.New(post, name)), health: health}, nil
	}
	return nil, fmt.Errorf("strands-decider: unknown target")
}
