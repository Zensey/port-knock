import json
import os
from datetime import datetime, timezone

import boto3


dynamodb = boto3.resource("dynamodb")


def handler(event, context):
    table_name = os.environ.get("LOG_TABLE_NAME", "log")
    table = dynamodb.Table(table_name)
    item = {
        "id": datetime.now(timezone.utc).isoformat(),
        "query_params": event.get("queryStringParameters") or {},
    }
    table.put_item(Item=item)

    return {
        "statusCode": 200,
        "headers": {"Content-Type": "application/json"},
        "body": json.dumps(
            {
                "message": "Hello world from AWS Lambda via Terraform!",
                "path": event.get("rawPath", "/"),
                "method": event.get("requestContext", {})
                .get("http", {})
                .get("method", "GET"),
            }
        ),
    }
