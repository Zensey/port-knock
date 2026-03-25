import base64
import os

import boto3
from boto3.dynamodb.conditions import Key


dynamodb = boto3.resource("dynamodb")


def handler(event, context):
    auth_header = (event.get("headers") or {}).get("authorization", "")

    if not auth_header.lower().startswith("basic "):
        return {"isAuthorized": False}

    try:
        decoded = base64.b64decode(auth_header[6:]).decode("utf-8")
        provided_user, provided_pass = decoded.split(":", 1)
    except Exception:
        return {"isAuthorized": False}

    table_name = os.environ.get("CREDENTIALS_TABLE_NAME", "credentials")
    table = dynamodb.Table(table_name)
    response = table.get_item(Key={"username": provided_user})
    item = response.get("Item")

    if item and item.get("password") == provided_pass:
        return {"isAuthorized": True}

    return {"isAuthorized": False}
