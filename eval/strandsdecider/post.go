package strandsdecider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/eval/systemone"
)

func signedPost(cfg aws.Config, u, service, region string, client *http.Client, now func() time.Time) systemone.Post {
	return func(ctx context.Context, _ string, body []byte) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		if err != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: %s: %w", u, err)}
		}
		req.Header.Set("Content-Type", jsonContentType)

		if err := sign(ctx, cfg, req, body, service, region, now()); err != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: %s: %w", u, err)}
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: %s: %w", u, eval.RequestCause(err))}
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return nil, fault(resp.StatusCode, fmt.Errorf("strands-decider: %s: %s%s", u, resp.Status, eval.BodySuffix(resp.Body)))
		}

		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, &eval.ProviderError{Err: fmt.Errorf("strands-decider: %s: read response: %w", u, err)}
		}
		return raw, nil
	}
}

func sign(ctx context.Context, cfg aws.Config, req *http.Request, body []byte, service, region string, at time.Time) error {
	switch {
	case cfg.Credentials == nil:
		return errors.New("no AWS credential source")
	case service == "":
		return errors.New("no AWS service to sign for")
	case region == "":
		return errors.New("no AWS region to sign for; set STRANDS_DECIDER_REGION or AWS_REGION")
	}

	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return fmt.Errorf("retrieve AWS credentials: %w", err)
	}
	sum := sha256.Sum256(body)
	return v4.NewSigner().SignHTTP(ctx, creds, req, hex.EncodeToString(sum[:]), service, region, at)
}

func signedHealth(cfg aws.Config, base, service, region string, client *http.Client, now func() time.Time) func(context.Context) (string, error) {
	u := base + "/health"
	return func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, healthTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		if err := sign(ctx, cfg, req, nil, service, region, now()); err != nil {
			return "", fmt.Errorf("strands-decider: %s: %w", u, err)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", fmt.Errorf("strands-decider: %s: %w", u, eval.RequestCause(err))
		}
		defer resp.Body.Close()
		return servedModel(u, resp)
	}
}

func fault(status int, err error) error {
	if status == http.StatusUnprocessableEntity || status == http.StatusRequestEntityTooLarge {
		return err
	}
	return &eval.ProviderError{Err: err}
}
