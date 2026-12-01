package strandsdecider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/eval/systemone"
)

type invokeAPI interface {
	Invoke(ctx context.Context, in *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error)
}

func lambdaPost(api invokeAPI, fn, qualifier string) systemone.Post {
	return func(ctx context.Context, _ string, body []byte) ([]byte, error) {
		in := &lambda.InvokeInput{
			FunctionName:   aws.String(fn),
			Payload:        body,
			InvocationType: types.InvocationTypeRequestResponse,
		}
		if qualifier != "" {
			in.Qualifier = aws.String(qualifier)
		}

		out, err := api.Invoke(ctx, in)
		if err != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: lambda function %s: %w", fn, err)}
		}
		if out.FunctionError != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: lambda function %s: %s", fn, functionError(*out.FunctionError, out.Payload))}
		}
		if out.StatusCode != 200 {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: lambda function %s: invocation answered status %d", fn, out.StatusCode)}
		}
		return out.Payload, nil
	}
}

func functionError(kind string, payload []byte) string {
	var e struct {
		ErrorType    string `json:"errorType"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(payload, &e); err != nil || e.ErrorMessage == "" {
		return fmt.Sprintf("%s: %s", kind, eval.BodySuffix(bytes.NewReader(payload)))
	}
	return fmt.Sprintf("%s: %s: %s", kind, e.ErrorType, e.ErrorMessage)
}
