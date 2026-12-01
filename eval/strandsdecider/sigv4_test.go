package strandsdecider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"

	"github.com/madxmike/gallant/eval"
	"github.com/madxmike/gallant/eval/systemone"
)

const (
	testAccessKey = "AKIDEXAMPLE"
	testSecret    = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
	testRegion    = "eu-west-1"
)

var testClock = func() time.Time { return time.Date(2026, time.December, 1, 9, 30, 0, 0, time.UTC) }

func testConfig(sessionToken string) aws.Config {
	return aws.Config{
		Region:      testRegion,
		Credentials: credentials.NewStaticCredentialsProvider(testAccessKey, testSecret, sessionToken),
	}
}

func verifySigV4(t *testing.T, r *http.Request, body []byte) error {
	t.Helper()

	const prefix = "AWS4-HMAC-SHA256 "
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, prefix) {
		return fmt.Errorf("Authorization = %q, want a SigV4 header", auth)
	}

	fields := map[string]string{}
	for _, part := range strings.Split(strings.TrimPrefix(auth, prefix), ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			fields[key] = value
		}
	}

	scope := strings.Split(fields["Credential"], "/")
	if len(scope) != 5 {
		return fmt.Errorf("Credential = %q, want key/date/region/service/aws4_request", fields["Credential"])
	}
	keyID, date, region, service := scope[0], scope[1], scope[2], scope[3]
	if keyID != testAccessKey || region != testRegion || service != "lambda" || scope[4] != "aws4_request" {
		return fmt.Errorf("Credential scope = %q, want %s/%s/lambda/aws4_request", fields["Credential"], testAccessKey, testRegion)
	}

	signed := strings.Split(fields["SignedHeaders"], ";")
	if !sort.StringsAreSorted(signed) {
		return fmt.Errorf("SignedHeaders = %q, want them sorted", fields["SignedHeaders"])
	}
	if !contains(signed, "host") || !contains(signed, "x-amz-date") {
		return fmt.Errorf("SignedHeaders = %q, want host and x-amz-date", fields["SignedHeaders"])
	}

	amzDate := r.Header.Get("X-Amz-Date")
	if amzDate == "" {
		return fmt.Errorf("X-Amz-Date is missing")
	}

	var headers strings.Builder
	for _, name := range signed {
		value := r.Header.Get(name)
		if name == "host" {
			value = r.Host
		}
		fmt.Fprintf(&headers, "%s:%s\n", name, strings.TrimSpace(value))
	}

	path := r.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	sum := sha256.Sum256(body)
	canonical := strings.Join([]string{
		r.Method,
		path,
		r.URL.RawQuery,
		headers.String(),
		fields["SignedHeaders"],
		hex.EncodeToString(sum[:]),
	}, "\n")

	canonicalSum := sha256.Sum256([]byte(canonical))
	toSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		strings.Join(scope[1:], "/"),
		hex.EncodeToString(canonicalSum[:]),
	}, "\n")

	want := hex.EncodeToString(hmacSHA256(signingKey(testSecret, date, region, service), toSign))
	if got := fields["Signature"]; got != want {
		return fmt.Errorf("Signature = %s, want %s", got, want)
	}
	return nil
}

func signingKey(secret, date, region, service string) []byte {
	key := hmacSHA256([]byte("AWS4"+secret), date)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	return hmacSHA256(key, "aws4_request")
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func signedServer(t *testing.T, answers string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if err := verifySigV4(t, r, body); err != nil {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, `{"message":%q}`, err.Error())
			return
		}
		if r.URL.Path == "/health" {
			fmt.Fprint(w, `{"model":"strands-decider-E4B-gemma4-v2-2611"}`)
			return
		}
		if want := systemone.Endpoint; r.URL.Path != want {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprintf(w, `{"message":"%s"}`, r.URL.Path)
			return
		}
		fmt.Fprint(w, answers)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSignedPostIsVerifiable(t *testing.T) {
	srv := signedServer(t, `{"answers":{"q0":{"type":"noul","noul":0.91}}}`)

	post := signedPost(testConfig(""), srv.URL+systemone.Endpoint, "lambda", testRegion, srv.Client(), testClock)
	raw, err := post(context.Background(), "", []byte(`{"state":"package main","questions":{}}`))
	if err != nil {
		t.Fatalf("post() error = %v", err)
	}
	if want := `{"answers":{"q0":{"type":"noul","noul":0.91}}}`; string(raw) != want {
		t.Errorf("post() = %s, want %s", raw, want)
	}
}

func TestSignedPostIsDeterministic(t *testing.T) {
	var signatures []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signatures = append(signatures, r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"answers":{}}`)
	}))
	defer srv.Close()

	post := signedPost(testConfig(""), srv.URL, "lambda", testRegion, srv.Client(), testClock)
	for range 2 {
		if _, err := post(context.Background(), "", []byte(`{"state":"x"}`)); err != nil {
			t.Fatalf("post() error = %v", err)
		}
	}
	if len(signatures) != 2 || signatures[0] != signatures[1] {
		t.Errorf("Authorization headers = %v, want the same signature from the same clock", signatures)
	}
}

func TestSignedPostSignsTheBody(t *testing.T) {
	var signatures []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signatures = append(signatures, r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"answers":{}}`)
	}))
	defer srv.Close()

	post := signedPost(testConfig(""), srv.URL, "lambda", testRegion, srv.Client(), testClock)
	for _, body := range []string{`{"state":"a"}`, `{"state":"b"}`} {
		if _, err := post(context.Background(), "", []byte(body)); err != nil {
			t.Fatalf("post(%s) error = %v", body, err)
		}
	}
	if len(signatures) == 2 && signatures[0] == signatures[1] {
		t.Error("two bodies produced one signature, so the payload is not covered")
	}
}

func TestSignedPostSendsTheSessionToken(t *testing.T) {
	var token, authorization string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token = r.Header.Get("X-Amz-Security-Token")
		authorization = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"answers":{}}`)
	}))
	defer srv.Close()

	post := signedPost(testConfig("temporary-token"), srv.URL, "lambda", testRegion, srv.Client(), testClock)
	if _, err := post(context.Background(), "", []byte(`{}`)); err != nil {
		t.Fatalf("post() error = %v", err)
	}
	if token != "temporary-token" {
		t.Errorf("X-Amz-Security-Token = %q, want %q", token, "temporary-token")
	}
	if !strings.Contains(authorization, "x-amz-security-token") {
		t.Errorf("Authorization = %q, want the token among the signed headers", authorization)
	}
}

func TestSignedPostReportsARejectedSignature(t *testing.T) {
	srv := signedServer(t, `{"answers":{}}`)

	forged := aws.Config{
		Region:      testRegion,
		Credentials: credentials.NewStaticCredentialsProvider(testAccessKey, "not-the-secret", ""),
	}
	post := signedPost(forged, srv.URL+systemone.Endpoint, "lambda", testRegion, srv.Client(), testClock)
	_, err := post(context.Background(), "", []byte(`{"state":"x"}`))

	var pe *eval.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("post() error = %v, want a provider error", err)
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("error = %q, want it to name the rejection", err)
	}
}

func TestSignRefusesAnIncompleteConfiguration(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "https://box/v1/systemone", nil)

	tests := map[string]struct {
		cfg     aws.Config
		service string
		region  string
		want    string
	}{
		"no credentials": {cfg: aws.Config{}, service: "lambda", region: testRegion, want: "credential"},
		"no service":     {cfg: testConfig(""), region: testRegion, want: "service"},
		"no region":      {cfg: testConfig(""), service: "lambda", want: "region"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := sign(context.Background(), tt.cfg, req, nil, tt.service, tt.region, testClock())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("sign() error = %v, want one naming %q", err, tt.want)
			}
		})
	}
}
