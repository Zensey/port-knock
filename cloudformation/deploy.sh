#!/usr/bin/env bash
# Deploy the AWS USB Shield stack via CloudFormation.
# Usage: ./deploy.sh [stack-name] [region] [project-name]

set -euo pipefail

STACK_NAME="${1:-aws-usb-shield}"
REGION="${2:-us-east-1}"
PROJECT_NAME="${3:-hello-world-web}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PACKAGED_TEMPLATE="${SCRIPT_DIR}/packaged.yaml"

echo "Determining AWS Account ID..."
ACCOUNT_ID=$(aws sts get-caller-identity --query Account --output text)
S3_BUCKET="cfn-assets-${ACCOUNT_ID}-${REGION}"

echo "Ensuring S3 bucket '${S3_BUCKET}' exists for Lambda packaging..."
if ! aws s3api head-bucket --bucket "${S3_BUCKET}" 2>/dev/null; then
    echo "Creating bucket ${S3_BUCKET} in ${REGION}..."
    if [ "${REGION}" = "us-east-1" ]; then
        aws s3api create-bucket --bucket "${S3_BUCKET}" --region "${REGION}"
    else
        aws s3api create-bucket --bucket "${S3_BUCKET}" --region "${REGION}" \
            --create-bucket-configuration LocationConstraint="${REGION}"
    fi
fi

echo "Packaging Lambda sources to s3://${S3_BUCKET}..."
aws cloudformation package \
  --template-file "${SCRIPT_DIR}/template.yaml" \
  --s3-bucket "${S3_BUCKET}" \
  --s3-prefix "${STACK_NAME}" \
  --output-template-file "${PACKAGED_TEMPLATE}" \
  --region "${REGION}"

echo "Deploying stack '${STACK_NAME}' to region '${REGION}'..."

aws cloudformation deploy \
  --template-file "${PACKAGED_TEMPLATE}" \
  --stack-name "${STACK_NAME}" \
  --region "${REGION}" \
  --capabilities CAPABILITY_NAMED_IAM \
  --parameter-overrides ProjectName="${PROJECT_NAME}"

echo ""
echo "Stack outputs:"
aws cloudformation describe-stacks \
  --stack-name "${STACK_NAME}" \
  --region "${REGION}" \
  --query "Stacks[0].Outputs" \
  --output table

ENDPOINT=$(aws cloudformation describe-stacks \
  --stack-name "${STACK_NAME}" \
  --region "${REGION}" \
  --query "Stacks[0].Outputs[?OutputKey=='HelloEndpoint'].OutputValue" \
  --output text)

echo ""
echo "Test the endpoint (replace <user>:<pass> with a credential from the credentials table):"
echo "  curl -u <user>:<pass> \"${ENDPOINT}\""
