# Deploy the AWS USB Shield stack via CloudFormation.
# Usage: .\deploy.ps1 [-StackName <name>] [-Region <region>] [-ProjectName <name>]

param(
    [string]$StackName = "aws-usb-shield",
    [string]$Region = "us-east-1",
    [string]$ProjectName = "hello-world-web"
)

$ErrorActionPreference = "Stop"
$TemplateFile = Join-Path $PSScriptRoot "template.yaml"
$PackagedFile = Join-Path $PSScriptRoot "packaged.yaml"

Write-Host "Determining AWS Account ID..."
$AccountId = aws sts get-caller-identity --query Account --output text
if ($LASTEXITCODE -ne 0) { throw "Failed to get AWS Account ID. Are credentials configured?" }

$S3Bucket = "cfn-assets-$AccountId-$Region"
Write-Host "Ensuring S3 bucket '$S3Bucket' exists for Lambda packaging..."
$null = aws s3api head-bucket --bucket $S3Bucket 2>&1
if ($LASTEXITCODE -ne 0) {
    Write-Host "Creating bucket $S3Bucket in $Region..."
    if ($Region -eq "us-east-1") {
        aws s3api create-bucket --bucket $S3Bucket --region $Region
    }
    else {
        aws s3api create-bucket --bucket $S3Bucket --region $Region --create-bucket-configuration LocationConstraint=$Region
    }
}

Write-Host "Packaging Lambda sources to s3://$S3Bucket..."
aws cloudformation package `
    --template-file $TemplateFile `
    --s3-bucket $S3Bucket `
    --s3-prefix $StackName `
    --output-template-file $PackagedFile `
    --region $Region

Write-Host "`nDeploying stack '$StackName' to region '$Region'..."

aws cloudformation deploy `
    --template-file $PackagedFile `
    --stack-name $StackName `
    --region $Region `
    --capabilities CAPABILITY_NAMED_IAM CAPABILITY_IAM CAPABILITY_AUTO_EXPAND `
    --parameter-overrides "ProjectName=$ProjectName"

Write-Host "`nStack outputs:"
aws cloudformation describe-stacks `
    --stack-name $StackName `
    --region $Region `
    --query "Stacks[0].Outputs" `
    --output table

$Endpoint = aws cloudformation describe-stacks `
    --stack-name $StackName `
    --region $Region `
    --query "Stacks[0].Outputs[?OutputKey=='HelloEndpoint'].OutputValue" `
    --output text

#Write-Host "`nTest the endpoint (replace <user>:<pass> with a credential from the credentials table):"
#Write-Host "  curl -u <user>:<pass> `"$Endpoint`""
