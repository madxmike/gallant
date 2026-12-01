package strandsdecider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/madxmike/gallant/eval"
)

type stubLambda struct {
	got *lambda.InvokeInput
	out *lambda.InvokeOutput
	err error
}

func (s *stubLambda) Invoke(_ context.Context, in *lambda.InvokeInput, _ ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
	s.got = in
	return s.out, s.err
}

func TestLambdaPostSendsTheRequestAsTheEvent(t *testing.T) {
	body := []byte(`{"state":"x","questions":{}}`)
	stub := &stubLambda{out: &lambda.InvokeOutput{StatusCode: 200, Payload: []byte(`{"answers":{}}`)}}

	raw, err := lambdaPost(stub, "decider", "")(context.Background(), "", body)
	if err != nil {
		t.Fatalf("post() error = %v", err)
	}
	if want := `{"answers":{}}`; string(raw) != want {
		t.Errorf("post() = %s, want %s", raw, want)
	}
	if got := aws.ToString(stub.got.FunctionName); got != "decider" {
		t.Errorf("FunctionName = %q, want %q", got, "decider")
	}
	if string(stub.got.Payload) != string(body) {
		t.Errorf("Payload = %s, want the System One request unchanged", stub.got.Payload)
	}
	if stub.got.Qualifier != nil {
		t.Errorf("Qualifier = %q, want none", aws.ToString(stub.got.Qualifier))
	}
	if stub.got.InvocationType != types.InvocationTypeRequestResponse {
		t.Errorf("InvocationType = %q, want %q", stub.got.InvocationType, types.InvocationTypeRequestResponse)
	}
}

func TestLambdaPostSendsTheQualifier(t *testing.T) {
	stub := &stubLambda{out: &lambda.InvokeOutput{StatusCode: 200, Payload: []byte(`{}`)}}
	if _, err := lambdaPost(stub, "decider", "live")(context.Background(), "", []byte(`{}`)); err != nil {
		t.Fatalf("post() error = %v", err)
	}
	if got := aws.ToString(stub.got.Qualifier); got != "live" {
		t.Errorf("Qualifier = %q, want %q", got, "live")
	}
}

func TestLambdaPostReportsAFunctionError(t *testing.T) {
	stub := &stubLambda{out: &lambda.InvokeOutput{
		StatusCode:    200,
		FunctionError: aws.String("Unhandled"),
		Payload:       []byte(`{"errorType":"ValueError","errorMessage":"state exceeds the 4096 token window"}`),
	}}

	_, err := lambdaPost(stub, "decider", "")(context.Background(), "", []byte(`{}`))
	var pe *eval.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("post() error = %v, want a provider error", err)
	}
	for _, want := range []string{"Unhandled", "ValueError", "4096 token window"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to include %q", err, want)
		}
	}
}

func TestLambdaPostReportsANonPayloadFailure(t *testing.T) {
	stub := &stubLambda{out: &lambda.InvokeOutput{
		StatusCode:    200,
		FunctionError: aws.String("Unhandled"),
		Payload:       []byte("Task timed out after 900.00 seconds"),
	}}

	_, err := lambdaPost(stub, "decider", "")(context.Background(), "", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "Task timed out") {
		t.Fatalf("post() error = %v, want the payload's own text", err)
	}
}

func TestLambdaPostReportsAStatus(t *testing.T) {
	stub := &stubLambda{out: &lambda.InvokeOutput{StatusCode: 413}}
	if _, err := lambdaPost(stub, "decider", "")(context.Background(), "", []byte(`{}`)); err == nil {
		t.Fatal("post() error = nil, want one naming the status")
	}
}
