package strandsdecider

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sagemakerruntime"
	"github.com/aws/aws-sdk-go-v2/service/sagemakerruntime/types"

	"github.com/madxmike/gallant/eval/systemone"
)

type invokeEndpointAPI interface {
	InvokeEndpoint(ctx context.Context, in *sagemakerruntime.InvokeEndpointInput, optFns ...func(*sagemakerruntime.Options)) (*sagemakerruntime.InvokeEndpointOutput, error)
}

func sageMakerPost(api invokeEndpointAPI, endpoint string) systemone.Post {
	return func(ctx context.Context, _ string, body []byte) ([]byte, error) {
		out, err := api.InvokeEndpoint(ctx, &sagemakerruntime.InvokeEndpointInput{
			EndpointName: aws.String(endpoint),
			Body:         body,
			ContentType:  aws.String(jsonContentType),
			Accept:       aws.String(jsonContentType),
		})
		if err != nil {
			return nil, fault(containerStatus(err), fmt.Errorf("strands-decider: sagemaker endpoint %s: %w", endpoint, sagemakerCause(err)))
		}
		return out.Body, nil
	}
}

func sagemakerCause(err error) error {
	var modelErr *types.ModelError
	if errors.As(err, &modelErr) && modelErr.OriginalStatusCode != nil {
		return fmt.Errorf("%w (container answered %d)", err, aws.ToInt32(modelErr.OriginalStatusCode))
	}
	return err
}

func containerStatus(err error) int {
	var modelErr *types.ModelError
	if errors.As(err, &modelErr) && modelErr.OriginalStatusCode != nil {
		return int(aws.ToInt32(modelErr.OriginalStatusCode))
	}
	return 0
}
