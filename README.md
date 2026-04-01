# AWS USB Shield

This project deploys an API Gateway HTTP API backed by two Lambda functions
(Python 3.12) and DynamoDB — one that handles requests and one that provides
HTTP Basic Auth — to AWS.

AWS resources created:

- API Gateway HTTP API with a `GET /` route
- Lambda authorizer (Basic Auth credentials stored in DynamoDB)
- Lambda handler (logs requests to DynamoDB)
- Two DynamoDB tables: `credentials` and `log`
- IAM roles with least-privilege policies

Two deployment methods are provided; both produce identical infrastructure.

---

## Option 1 — Terraform

### Prerequisites

- Terraform >= 1.5
- AWS credentials configured (e.g. `aws configure`)

### Files

| File | Description |
|------|-------------|
| `main.tf` | All infrastructure resources |
| `variables.tf` | Configurable values |
| `outputs.tf` | Deployment outputs |
| `lambda/handler.py` | Request handler Lambda |
| `lambda/auth.py` | Basic Auth authorizer Lambda |
| `terraform.tfvars.example` | Sample variable overrides |

### Deploy

```bash
terraform init
terraform plan
terraform apply
```

After apply, Terraform prints `api_url` and `hello_endpoint`.

Test the endpoint (add a credential item to the DynamoDB credentials table first):

```bash
curl -u <user>:<pass> "$(terraform output -raw hello_endpoint)"
```

### Customize

```bash
terraform apply -var="aws_region=us-west-2" -var="project_name=my-app"
```

Or create a `terraform.tfvars` file (see `terraform.tfvars.example`).

### Destroy

```bash
terraform destroy
```

---

## Option 2 — AWS CloudFormation

### Prerequisites

- AWS CLI v2 with credentials configured (e.g. `aws configure`)
- Permissions to create Lambda, IAM, API Gateway, and DynamoDB resources

### Files

| File | Description |
|------|-------------|
| `cloudformation/template.yaml` | CloudFormation template (all resources) |
| `cloudformation/deploy.sh` | Deploy script for Linux / macOS |
| `cloudformation/deploy.ps1` | Deploy script for Windows |

### Deploy

**Linux / macOS:**

```bash
chmod +x cloudformation/deploy.sh
./cloudformation/deploy.sh [stack-name] [region] [project-name]
# defaults: aws-usb-shield  us-east-1  hello-world-web
```

**Windows (PowerShell):**

```powershell
.\cloudformation\deploy.ps1 [-StackName <name>] [-Region <region>] [-ProjectName <name>]
```

**Or deploy manually with the AWS CLI (requires an S3 bucket for packaging):**

```bash
# 1. Package the Lambda code to S3
aws cloudformation package \
  --template-file cloudformation/template.yaml \
  --s3-bucket YOUR_S3_BUCKET_NAME \
  --output-template-file cloudformation/packaged.yaml

# 2. Deploy the packaged template
aws cloudformation deploy \
  --template-file cloudformation/packaged.yaml \
  --stack-name aws-usb-shield \
  --region us-east-1 \
  --capabilities CAPABILITY_NAMED_IAM \
  --parameter-overrides ProjectName=hello-world-web
```

After deployment, retrieve the endpoint:

```bash
aws cloudformation describe-stacks \
  --stack-name aws-usb-shield \
  --query "Stacks[0].Outputs" \
  --output table
```

Test the endpoint (add a credential item to the DynamoDB credentials table first):

```bash
curl -u <user>:<pass> "<HelloEndpoint value>"
```

### Customize

Pass `--parameter-overrides ProjectName=my-app` to the deploy command, or edit
`cloudformation/template.yaml` directly.

### Destroy

```bash
aws cloudformation delete-stack --stack-name aws-usb-shield --region us-east-1
```

---

## Adding credentials

Both deployment methods use the same DynamoDB `<project-name>-credentials` table.
Add a user with the AWS CLI:

```bash
aws dynamodb put-item \
  --table-name hello-world-web-credentials \
  --item '{"username": {"S": "admin"}, "password": {"S": "secret"}}'
```

## Cleanup

```bash
terraform destroy
```
