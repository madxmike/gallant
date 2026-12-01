package strandsdecider

import (
	"fmt"
	"net/url"
	"strings"
)

// Kind is how a Strands Decider deployment must be reached.
type Kind int

const (
	// KindHTTP is an unsigned HTTP server, such as `strands-decider serve` on
	// the local machine.
	KindHTTP Kind = iota
	// KindSageMaker is a SageMaker real-time endpoint.
	KindSageMaker
	// KindLambda is a Lambda function invoked directly.
	KindLambda
	// KindSignedHTTP is an IAM-authenticated HTTP endpoint, such as a Lambda
	// Function URL whose AuthType is AWS_IAM.
	KindSignedHTTP
)

// The schemes STRANDS_DECIDER_HOST may name, in addition to http and https. A
// target is written as a URI so one environment variable says both where a
// deployment is and how it must be reached.
const (
	schemeSageMaker = "sagemaker"
	schemeLambda    = "lambda"
	schemeAWS       = "aws"
)

// Target is where a Strands Decider deployment answers and how it must be
// reached. ParseTarget is its only constructor, so a Target always describes a
// value the grammar allows.
type Target struct {
	kind Kind

	// url is the base URL of a KindHTTP or KindSignedHTTP deployment, with no
	// trailing slash.
	url string

	// name is the SageMaker endpoint name of a KindSageMaker deployment, or the
	// function name or ARN of a KindLambda one.
	name string

	// qualifier is the Lambda alias or version a KindLambda deployment invokes.
	// It is empty for the function's $LATEST.
	qualifier string

	// service and region scope the SigV4 signature of a KindSignedHTTP
	// deployment. Region may be empty, in which case the SDK configuration
	// supplies it; service may be empty, in which case the provider's
	// environment supplies it.
	service string
	region  string
}

// ParseTarget reads a STRANDS_DECIDER_HOST value. An empty value is the local
// server, a scheme-less value is a plain host as STRANDS_DECIDER_HOST has
// always allowed, and a URI names one of the AWS transports:
//
//	127.0.0.1:8000                    unsigned HTTP, the local server
//	https://decider.example.com       unsigned HTTPS
//	sagemaker://my-endpoint           SageMaker InvokeEndpoint
//	lambda://my-function              Lambda Invoke
//	lambda://arn:aws:lambda:...:function:my-function
//	aws://abc123.lambda-url.eu-west-1.on.aws   SigV4-signed HTTP
func ParseTarget(host string) (Target, error) {
	if host == "" {
		return Target{kind: KindHTTP, url: defaultHost}, nil
	}

	scheme, rest, ok := strings.Cut(host, "://")
	if !ok {
		return parseHTTPTarget("http", host)
	}

	switch scheme {
	case "http", "https":
		return parseHTTPTarget(scheme, rest)
	case schemeSageMaker:
		return parseSageMakerTarget(rest)
	case schemeLambda:
		return parseLambdaTarget(rest)
	case schemeAWS:
		return parseSignedTarget(rest)
	}
	return Target{}, fmt.Errorf("strands-decider: %q: unknown target scheme %q (want http, https, sagemaker, lambda or aws)", host, scheme)
}

func parseHTTPTarget(scheme, rest string) (Target, error) {
	u, err := url.Parse(scheme + "://" + rest)
	if err != nil {
		return Target{}, fmt.Errorf("strands-decider: %s://%s: %w", scheme, rest, err)
	}
	if u.Host == "" {
		return Target{}, fmt.Errorf("strands-decider: %s://%s: no host", scheme, rest)
	}
	return Target{kind: KindHTTP, url: strings.TrimRight(u.Scheme+"://"+u.Host+u.Path, "/")}, nil
}

// parseSageMakerTarget reads an endpoint name. An endpoint name holds letters,
// numbers and hyphens, so anything else is a wrong target rather than a name.
func parseSageMakerTarget(rest string) (Target, error) {
	name := strings.Trim(rest, "/")
	if name == "" {
		return Target{}, fmt.Errorf("strands-decider: sagemaker:// needs an endpoint name, as in sagemaker://my-endpoint")
	}
	if strings.ContainsAny(name, "/:#?& ") {
		return Target{}, fmt.Errorf("strands-decider: sagemaker://%s: %q is not an endpoint name", rest, name)
	}
	return Target{kind: KindSageMaker, name: name}, nil
}

// parseLambdaTarget reads a function name or ARN, with an optional qualifier
// naming an alias or version, as in lambda://my-function?qualifier=live.
func parseLambdaTarget(rest string) (Target, error) {
	raw, query, hasQuery := strings.Cut(rest, "?")
	name := strings.Trim(raw, "/")
	if name == "" {
		return Target{}, fmt.Errorf("strands-decider: lambda:// needs a function name or ARN, as in lambda://my-function")
	}
	if strings.ContainsAny(name, " \t") {
		return Target{}, fmt.Errorf("strands-decider: lambda://%s: %q is not a function name", rest, name)
	}

	t := Target{kind: KindLambda, name: name}
	if !hasQuery {
		return t, nil
	}
	values, err := url.ParseQuery(query)
	if err != nil {
		return Target{}, fmt.Errorf("strands-decider: lambda://%s: %w", rest, err)
	}
	for key := range values {
		if key != "qualifier" {
			return Target{}, fmt.Errorf("strands-decider: lambda://%s: unknown parameter %q (want qualifier)", rest, key)
		}
	}
	t.qualifier = values.Get("qualifier")
	return t, nil
}

// parseSignedTarget reads a host[:port][/path] that answers IAM-authenticated
// HTTP. The scheme is forced to https, because a signed request to a plain HTTP
// endpoint would ship a signature anyone on the path can replay.
func parseSignedTarget(rest string) (Target, error) {
	u, err := url.Parse("https://" + rest)
	if err != nil {
		return Target{}, fmt.Errorf("strands-decider: aws://%s: %w", rest, err)
	}
	if u.Host == "" {
		return Target{}, fmt.Errorf("strands-decider: aws:// needs a host, as in aws://abc.lambda-url.eu-west-1.on.aws")
	}
	service, region := inferScope(u.Hostname())
	return Target{
		kind:    KindSignedHTTP,
		url:     strings.TrimRight("https://"+u.Host+u.Path, "/"),
		service: service,
		region:  region,
	}, nil
}

// inferScope reads the SigV4 service and region from a host whose own name
// states them. A Lambda Function URL does: the label before ".on.aws" is the
// region and the one four from the end distinguishes a function URL from a
// plain API gateway host. A host that says nothing returns empty values, and
// the provider's environment supplies them instead.
func inferScope(host string) (service, region string) {
	labels := strings.Split(host, ".")
	if n := len(labels); n >= 5 && labels[n-4] == "lambda-url" && labels[n-2] == "on" && labels[n-1] == "aws" {
		return "lambda", labels[n-3]
	}
	return "", ""
}
