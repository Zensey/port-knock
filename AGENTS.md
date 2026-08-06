# AGENTS.md

This file provides project-specific guidance for AI coding agents working in this repository.

# AWS Knock Knock service

Port knocking service with dashboard.
User can add their server IP from dashboard. Knock service sends users' IP to their servers periodically.
User can have multiple server IPs.

## Project Overview

AWS Knock Knock service is an infrastructure + serverless application with:
- Terraform files at repository root for AWS infrastructure definitions.
- AWS SAM/CloudFormation template in `cloudformation/template.yaml`.
- Go Lambda functions in `lambda-go/` and `lambda-go-poller/`.

## Core Commands

Run from repository root unless stated otherwise.

### Terraform (not used)
- `terraform init`
- `terraform plan`
- `terraform apply`

### SAM/CloudFormation
Run from `cloudformation/`:
- `sam build`
- `sam deploy`

### Go Lambdas
Run from each lambda directory:
- `go mod tidy`
- `go build ./...`

## Coding Conventions

- Use AWS SDK for Go v2 for new or updated AWS calls.
- Keep changes minimal and focused; avoid unrelated refactors.
- Preserve existing naming and environment variable conventions.
- Do not commit secrets or real credentials.

## Deployment Safety

- Before deploy, ensure both Lambda modules compile successfully.
- Prefer explicit CloudWatch log retention policy management.
- Be careful with CloudFormation resources that may already exist (for example, log groups with fixed names).

## Agent Behavior Expectations

- Read relevant files before editing.
- Validate changes with local build checks when possible.
- If a deploy/build fails, identify root cause and propose the smallest safe fix.
