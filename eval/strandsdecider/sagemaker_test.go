package strandsdecider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sagemakerruntime"
	"github.com/aws/aws-sdk-go-v2/service/sagemakerruntime/types"

	"github.com/madxmike/gallant/eval"
)

type stubSageMaker struct {
	got *sagemakerruntime.InvokeEndpointInput
	out *sagemakerruntime.InvokeEndpointOutput
	err error
}

func (s *stubSageMaker) InvokeEndpoint(_ context.Context, in *sagemakerruntime.InvokeEndpointInput, _ ...func(*sagemakerruntime.Options)) (*sagemakerruntime.InvokeEndpointOutput, error) {
	s.got = in
	return s.out, s.err
}

func TestSageMakerPostAsksTheEndpoint(t *testing.T) {
	body := []byte(`{"state":"x","questions":{}}`)
	stub := &stubSageMaker{out: &sagemakerruntime.InvokeEndpointOutput{Body: []byte(`{"answers":{}}`)}}

	raw, err := sageMakerPost(stub, "decider-e4b")(context.Background(), "ignored", body)
	if err != nil {
		t.Fatalf("post() error = %v", err)
	}
	if want := `{"answers":{}}`; string(raw) != want {
		t.Errorf("post() = %s, want %s", raw, want)
	}
	if got := aws.ToString(stub.got.EndpointName); got != "decider-e4b" {
		t.Errorf("EndpointName = %q, want %q", got, "decider-e4b")
	}
	if got := aws.ToString(stub.got.ContentType); got != jsonContentType {
		t.Errorf("ContentType = %q, want %q", got, jsonContentType)
	}
	if string(stub.got.Body) != string(body) {
		t.Errorf("Body = %s, want the System One request unchanged", stub.got.Body)
	}
}

func TestSageMakerPostKeepsTheContainerStatus(t *testing.T) {
	status := int32(500)
	sdkErr := &types.ModelError{Message: aws.String("container crashed"), OriginalStatusCode: &status}

	_, err := sageMakerPost(&stubSageMaker{err: sdkErr}, "decider")(context.Background(), "", []byte(`{}`))
	var pe *eval.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("post() error = %v, want a provider error", err)
	}
	if !strings.Contains(err.Error(), "container answered 500") || !strings.Contains(err.Error(), "container crashed") {
		t.Errorf("error = %q, want it to name the container's status and message", err)
	}
}

func TestSageMakerPostLeavesAnOversizedFileToThatFile(t *testing.T) {
	status := int32(422)
	sdkErr := &types.ModelError{Message: aws.String("state exceeds the 4096 token window"), OriginalStatusCode: &status}

	_, err := sageMakerPost(&stubSageMaker{err: sdkErr}, "decider")(context.Background(), "", []byte(`{}`))
	if err == nil {
		t.Fatal("post() error = nil, want the rejection")
	}
	var pe *eval.ProviderError
	if errors.As(err, &pe) {
		t.Fatalf("post() error = %v, want a plain error so the file is named", err)
	}
	if !strings.Contains(err.Error(), "422") {
		t.Errorf("error = %q, want it to name the status", err)
	}
}
