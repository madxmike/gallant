package strandsdecider

import (
	"strings"
	"testing"
)

func TestParseTargetAccepts(t *testing.T) {
	tests := map[string]Target{
		"":                         {kind: KindHTTP, url: defaultHost},
		"127.0.0.1:8000":           {kind: KindHTTP, url: "http://127.0.0.1:8000"},
		"http://box:9000":          {kind: KindHTTP, url: "http://box:9000"},
		"https://box:443/":         {kind: KindHTTP, url: "https://box:443"},
		"https://box/decider":      {kind: KindHTTP, url: "https://box/decider"},
		"sagemaker://my-endpoint":  {kind: KindSageMaker, name: "my-endpoint"},
		"sagemaker://my-endpoint/": {kind: KindSageMaker, name: "my-endpoint"},
		"lambda://my-function":     {kind: KindLambda, name: "my-function"},
		"lambda://my-function?qualifier=live": {
			kind: KindLambda, name: "my-function", qualifier: "live",
		},
		"lambda://arn:aws:lambda:eu-west-1:123456789012:function:decider": {
			kind: KindLambda, name: "arn:aws:lambda:eu-west-1:123456789012:function:decider",
		},
		"aws://abc123.lambda-url.eu-west-1.on.aws": {
			kind:    KindSignedHTTP,
			url:     "https://abc123.lambda-url.eu-west-1.on.aws",
			service: "lambda", region: "eu-west-1",
		},
		"aws://abc123.lambda-url.us-east-1.on.aws/v1/systemone": {
			kind:    KindSignedHTTP,
			url:     "https://abc123.lambda-url.us-east-1.on.aws/v1/systemone",
			service: "lambda", region: "us-east-1",
		},
		"aws://decider.internal:8443": {kind: KindSignedHTTP, url: "https://decider.internal:8443"},
	}
	for host, want := range tests {
		got, err := ParseTarget(host)
		if err != nil {
			t.Errorf("ParseTarget(%q) error = %v", host, err)
			continue
		}
		if got != want {
			t.Errorf("ParseTarget(%q) = %+v, want %+v", host, got, want)
		}
	}
}

func TestParseTargetRejects(t *testing.T) {
	tests := map[string]string{
		"http://":                "no host",
		"ftp://box":              "unknown target scheme",
		"sagemaker://":           "needs an endpoint name",
		"sagemaker://has/slash":  "not an endpoint name",
		"sagemaker://name:1":     "not an endpoint name",
		"lambda://":              "needs a function name",
		"lambda://fn alias":      "not a function name",
		"lambda://fn?alias=live": "unknown parameter",
		"aws://":                 "needs a host",
	}
	for host, want := range tests {
		_, err := ParseTarget(host)
		if err == nil {
			t.Errorf("ParseTarget(%q) error = nil, want one naming %q", host, want)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("ParseTarget(%q) error = %q, want it to name %q", host, err, want)
		}
	}
}

func TestInferScopeOnlyClaimsFunctionURLs(t *testing.T) {
	tests := map[string]struct{ service, region string }{
		"abc.lambda-url.eu-west-1.on.aws":           {"lambda", "eu-west-1"},
		"a.b.lambda-url.us-east-2.on.aws":           {"lambda", "us-east-2"},
		"runtime.sagemaker.eu-west-1.amazonaws.com": {},
		"lambda-url.eu-west-1.on.aws":               {},
		"example.com":                               {},
	}
	for host, want := range tests {
		service, region := inferScope(host)
		if service != want.service || region != want.region {
			t.Errorf("inferScope(%q) = %q, %q, want %q, %q", host, service, region, want.service, want.region)
		}
	}
}
