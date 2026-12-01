# Strands Decider v2 on AWS

A local server and an AWS deployment take the same request body. gallant uses the
same provider for both. The `STRANDS_DECIDER_HOST` value selects the deployment.

The table below shows the value for each AWS deployment. The example also shows
how to test a deployment before you use gallant.

This example has no terminal recording. A recording needs an AWS account and a
deployment that needs about ten minutes to build.

## Deployment to target

The Decider repository contains the deployments in its `deploy/` directory. The
table below shows the value for each deployment.

| Deployment | `STRANDS_DECIDER_HOST` | IAM permission |
| --- | --- | --- |
| Local server (`strands-decider serve`) | `127.0.0.1:8000` | none |
| SageMaker endpoint (`deploy/sagemaker/`) | `sagemaker://<endpoint-name>` | `sagemaker:InvokeEndpoint` |
| Lambda on CPU with a Function URL (`deploy/lambda/`) | `aws://<id>.lambda-url.<region>.on.aws` | `lambda:InvokeFunctionUrl` |
| Lambda on CPU, direct call | `lambda://<function-name>?qualifier=live` | `lambda:InvokeFunction` |
| Lambda on GPU (`deploy/lambda-gpu/`) | `lambda://<function-arn>` | `lambda:InvokeFunction` |

Use SageMaker when you can. AWS continues to develop Decider for this deployment.
A real-time endpoint keeps the model in memory. You do not build an Amazon
Resource Name (ARN) or a URL.

## Credentials

gallant stores no credentials. The AWS software development kit (SDK) reads them
from its standard chain. A laptop uses `AWS_PROFILE` or single sign-on (SSO). A
continuous integration (CI) job uses the role of the task or the instance. Both
run the same command.

```sh
export STRANDS_DECIDER_HOST=sagemaker://strands-decider-e4b
export STRANDS_DECIDER_REGION=eu-west-1   # only when the profile has no region

gallant --provider strands-decider .
```

The credentials must permit the call. The policy below is the minimum for a
SageMaker endpoint. Replace the resource with your own.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "sagemaker:InvokeEndpoint",
      "Resource": "arn:aws:sagemaker:eu-west-1:111122223333:endpoint/strands-decider-e4b"
    }
  ]
}
```

For a Lambda target, change the action and the resource. The action is
`lambda:InvokeFunction`. Add `lambda:InvokeFunctionUrl` for a Function URL. The
resource is `arn:aws:lambda:<region>:<account>:function:<name>`.

## Test the deployment first

Test the deployment before you run gallant. A failure then belongs to AWS, not to
gallant. The three commands below show the answer.

```sh
# SageMaker endpoint
aws sagemaker-runtime invoke-endpoint \
  --endpoint-name strands-decider-e4b \
  --content-type application/json \
  --body '{"state":"Help! My payouts have been failing for 3 days!","questions":{"is_urgent":{"type":"noul","instructions":"Does this convey urgency?"}}}' \
  answer.json && cat answer.json

# Lambda Function URL
awscurl --service lambda --region eu-west-1 -X POST \
  -H 'content-type: application/json' \
  -d '{"state":"Help!","questions":{"is_urgent":{"type":"noul","instructions":"Is this urgent?"}}}' \
  https://<id>.lambda-url.eu-west-1.on.aws/v1/systemone

# Lambda, direct call
aws lambda invoke --function-name strands-decider --cli-binary-format raw-in-base64-out \
  --payload '{"state":"Help!","questions":{"is_urgent":{"type":"noul","instructions":"Is this urgent?"}}}' \
  answer.json && cat answer.json
```

Each command returns the same JSON. gallant reads the `answers` object.

```json
{"model": "strands-decider-E4B-gemma4-v2-2611", "answers": {"is_urgent": {"type": "noul", "noul": 0.86}}, "usage": {"input_tokens": 86, "output_tokens": 1}, "latency_ms": 1032.7}
```

If these commands work, gallant works. gallant sends the same body to the same
path. It signs the request in the same way.

## Limits

- **Time.** A warm GPU answers in less than one second. A CPU Lambda needs 1.6
  to 2.4 seconds for a short state. A state of about 4,000 tokens needs 29 to 45
  seconds. A new execution environment needs up to 30 seconds to start. It needs
  about 6 seconds with SnapStart. gallant allows two minutes for each request. It
  sends one request at a time.
- **Context window.** The checkpoints train on 4,096 tokens. The Gemma 4 torsos
  serve 32,768 tokens with `--max-batch 4 --max-batch-tokens 34000`. The server
  truncates a longer file. If the server runs with `--strict-window`, it refuses
  the file. gallant then reports the file.
- **Model name.** `--model` is a label. The deployment answers as the checkpoint
  that it loaded. It reports this checkpoint from `/health`. gallant warns when
  the two names differ.

## Run it

gallant needs rules only. Any rule set works. This example uses the comments rule,
so the example stays about transport.

```sh
STRANDS_DECIDER_HOST=sagemaker://strands-decider-e4b \
  gallant --provider strands-decider \
  --rules examples/comments/rules examples/comments
```
