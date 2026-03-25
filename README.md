# Terraform AWS Hello World Web Handler

This project deploys a simple web handler to AWS using Terraform:

- AWS Lambda (Python 3.12)
- API Gateway HTTP API
- IAM role with basic Lambda logging permissions

## Prerequisites

- Terraform >= 1.5
- AWS credentials configured (for example via `aws configure`)
- Permission to create Lambda, IAM, and API Gateway resources

## Files

- `main.tf`: infrastructure resources
- `variables.tf`: configurable values
- `outputs.tf`: deployment outputs
- `lambda/handler.py`: Hello world handler code
- `terraform.tfvars.example`: sample variable overrides

## Deploy

```bash
terraform init
terraform plan
terraform apply
```

After apply, Terraform prints:

- `api_url`
- `hello_endpoint`

Test the endpoint:

```bash
curl "$(terraform output -raw hello_endpoint)"
```

Expected response:

```json
{
  "message": "Hello world from AWS Lambda via Terraform!",
  "path": "/",
  "method": "GET"
}
```

## Customize

Set variables at apply time:

```bash
terraform apply -var="aws_region=us-west-2" -var="project_name=my-hello-app"
```

Or create a `terraform.tfvars` file.

## Cleanup

```bash
terraform destroy
```
