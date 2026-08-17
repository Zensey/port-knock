package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func init() {
	if err := initAuth(); err != nil {
		log.Fatalf("Auth init failed: %v", err)
	}
}

// getCookie is a helper to parse API Gateway V2 cookies
func getCookie(req events.APIGatewayV2HTTPRequest, name string) string {
	dummyReq := &http.Request{Header: http.Header{}}
	for _, c := range req.Cookies {
		dummyReq.Header.Add("Cookie", c)
	}
	if cookie, err := dummyReq.Cookie(name); err == nil {
		return cookie.Value
	}
	return ""
}

func handler(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	path := req.RequestContext.HTTP.Path

	switch path {
	case "/login":
		return handleLogin(req)
	case "/callback":
		return handleCallback(ctx, req)
	case "/logout":
		return handleLogout(req)
	case "/logout__":
		return handlePostLogout(req)
	case "/iot-provision":
		return handleIotProvision(ctx, req)
	case "/iot-ping":
		return handleIotPing(ctx, req)
	default:
		return handleDefault(ctx, req)
	}
}

func handleLogin(req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	state := generateState()
	url := oauth2Config.AuthCodeURL(state)

	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusFound,
		Headers: map[string]string{
			"Location":   url,
			"Set-Cookie": "oauth_state=" + state + "; Path=/; HttpOnly; Secure; SameSite=Lax",
		},
	}, nil
}

func handleCallback(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	code := req.QueryStringParameters["code"]
	state := req.QueryStringParameters["state"]

	if code == "" || state == "" {
		return events.APIGatewayV2HTTPResponse{StatusCode: 400, Body: "Missing code or state metadata"}, nil
	}

	// Validate state:
	expectedState := getCookie(req, "oauth_state")
	if expectedState == "" || expectedState != state {
		return events.APIGatewayV2HTTPResponse{StatusCode: 400, Body: "Invalid or missing state cookie (CSRF mismatch)"}, nil
	}

	token, err := oauth2Config.Exchange(ctx, code)
	if err != nil {
		log.Printf("Token exchange error: %v", err)
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "Token exchange failed"}, nil
	}

	// In Cognito, ID token contains user information
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok {
		return events.APIGatewayV2HTTPResponse{StatusCode: 500, Body: "No id_token in response"}, nil
	}

	// Clear oauth_state cookie, and set valid id_token (could also set access_token)
	cookieStr := "id_token=" + rawIDToken + "; Path=/; HttpOnly; Secure; SameSite=Lax"
	clearStateCookie := "oauth_state=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT"

	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusFound,
		Headers: map[string]string{
			"Location": "/", // Redirect back to index/main user endpoint
		},
		Cookies: []string{
			cookieStr,
			clearStateCookie,
		},
	}, nil
}

func handleLogout(req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	// Construct Cognito logout URL
	cognitoDomain := os.Getenv("COGNITO_DOMAIN")
	clientID := os.Getenv("CLIENT_ID")
	logoutURL := os.Getenv("LOGOUT_URL") // Application's callback for post-logout

	redirectLocation := "/login"
	if cognitoDomain != "" && clientID != "" && logoutURL != "" {
		redirectLocation = fmt.Sprintf("%s/logout?client_id=%s&logout_uri=%s", cognitoDomain, clientID, logoutURL)
	}

	// Clear the authentication token to securely log out the user
	return events.APIGatewayV2HTTPResponse{
		StatusCode: http.StatusFound,
		Headers: map[string]string{
			"Location": redirectLocation,
		},
		Cookies: []string{
			"id_token=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT",
		},
	}, nil
}

func handlePostLogout(req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	// After Cognito logs the user out, it redirects here.
	// We can show a simple logged-out message, or redirect them back to the login page.
	body := `
        <html>
        <head><title>Logged Out</title></head>
        <body>
            <h1>You have been successfully logged out.</h1>
            <a href="/login">Click here to log in again</a>
        </body>
        </html>
    `
	return events.APIGatewayV2HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/html",
		},
		Body: body,
	}, nil
}

func parseServerIPFromRequest(req events.APIGatewayV2HTTPRequest) string {
	body := req.Body
	if req.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return ""
		}
		body = string(decoded)
	}

	values, err := url.ParseQuery(body)
	if err != nil {
		return ""
	}

	return strings.TrimSpace(values.Get("server_ip"))
}

func parseFormValues(req events.APIGatewayV2HTTPRequest) (url.Values, error) {
	body := req.Body
	if req.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return nil, err
		}
		body = string(decoded)
	}

	return url.ParseQuery(body)
}

func upsertClientIPRecord(ctx context.Context, tableName, subject, clientIP string) error {
	if tableName == "" {
		return nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}

	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	updateExpression := "SET #timestamp = :timestamp"
	expressionAttributeNames := map[string]string{
		"#timestamp": "timestamp",
	}
	expressionAttributeValues := map[string]types.AttributeValue{
		":timestamp": &types.AttributeValueMemberS{Value: timestamp},
	}

	if clientIP == "" {
		return nil
	}

	updateExpression += ", #ip = :ip"
	expressionAttributeNames["#ip"] = "ip"
	expressionAttributeValues[":ip"] = &types.AttributeValueMemberS{Value: clientIP}

	svc := dynamodb.NewFromConfig(cfg)
	_, err = svc.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &tableName,
		Key: map[string]types.AttributeValue{
			"clientID": &types.AttributeValueMemberS{Value: subject},
		},
		UpdateExpression:          &updateExpression,
		ExpressionAttributeNames:  expressionAttributeNames,
		ExpressionAttributeValues: expressionAttributeValues,
	})
	return err
}

func upsertServerIPRecord(ctx context.Context, tableName, subject, serverIP string) error {
	if tableName == "" || subject == "" || serverIP == "" {
		return nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}

	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	svc := dynamodb.NewFromConfig(cfg)
	_, err = svc.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &tableName,
		Key: map[string]types.AttributeValue{
			"subject": &types.AttributeValueMemberS{Value: subject},
		},
		UpdateExpression: awsString("ADD #serverIPs :serverIPSet SET #timestamp = :timestamp"),
		ExpressionAttributeNames: map[string]string{
			"#serverIPs": "serverIPs",
			"#timestamp": "timestamp",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":serverIPSet": &types.AttributeValueMemberSS{Value: []string{serverIP}},
			":timestamp":   &types.AttributeValueMemberS{Value: timestamp},
		},
	})
	return err
}

func deleteServerIPRecord(ctx context.Context, tableName, subject, serverIP string) error {
	if tableName == "" || subject == "" || serverIP == "" {
		return nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}

	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	svc := dynamodb.NewFromConfig(cfg)
	_, err = svc.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: &tableName,
		Key: map[string]types.AttributeValue{
			"subject": &types.AttributeValueMemberS{Value: subject},
		},
		UpdateExpression: awsString("DELETE #serverIPs :serverIPSet SET #timestamp = :timestamp"),
		ExpressionAttributeNames: map[string]string{
			"#serverIPs": "serverIPs",
			"#timestamp": "timestamp",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":serverIPSet": &types.AttributeValueMemberSS{Value: []string{serverIP}},
			":timestamp":   &types.AttributeValueMemberS{Value: timestamp},
		},
	})
	return err
}

func getServerIPs(ctx context.Context, tableName, subject string) ([]string, error) {
	if tableName == "" || subject == "" {
		return []string{}, nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}

	svc := dynamodb.NewFromConfig(cfg)
	out, err := svc.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: &tableName,
		Key: map[string]types.AttributeValue{
			"subject": &types.AttributeValueMemberS{Value: subject},
		},
		ConsistentRead: awsBool(true),
	})
	if err != nil {
		return nil, err
	}

	if out.Item == nil {
		return []string{}, nil
	}

	serverIPs := []string{}
	if attr, ok := out.Item["serverIPs"]; ok {
		if ss, ok := attr.(*types.AttributeValueMemberSS); ok {
			serverIPs = append(serverIPs, ss.Value...)
		}
	}

	sort.Strings(serverIPs)
	return serverIPs, nil
}

func awsBool(v bool) *bool {
	return &v
}

func awsString(v string) *string {
	return &v
}

func handleDefault(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	idToken := getCookie(req, "id_token")
	if idToken == "" {
		// No auth token, redirect to login
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers: map[string]string{
				"Location": "/login",
			},
		}, nil
	}

	// Validate token using JWKS
	parsedToken, err := validateToken(ctx, idToken)
	if err != nil {
		log.Printf("Token validation failed: %v", err)
		// Token is invalid/expired, redirect to login
		return events.APIGatewayV2HTTPResponse{
			StatusCode: http.StatusFound,
			Headers: map[string]string{
				"Location": "/login",
			},
			Cookies: []string{"id_token=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT"}, // clear token
		}, nil
	}

	// === Authorization Success ===
	subject := parsedToken.Subject()
	email, _ := parsedToken.Get("email")
	clientIP := req.RequestContext.HTTP.SourceIP
	statusMessage := ""
	clientIpTable := os.Getenv("CLIENT_IP_TABLE_NAME")
	serverIpTable := os.Getenv("SERVER_IP_TABLE_NAME")
	serverIPs := []string{}

	if req.RequestContext.HTTP.Method == http.MethodPost {
		values, parseErr := parseFormValues(req)
		if parseErr != nil {
			statusMessage = "Invalid form payload"
		} else {
			action := strings.TrimSpace(values.Get("action"))
			if action == "delete" {
				deleteIP := strings.TrimSpace(values.Get("delete_ip"))
				if deleteIP == "" {
					statusMessage = "Server IP is required"
				} else {
					err = deleteServerIPRecord(ctx, serverIpTable, subject, deleteIP)
					if err != nil {
						log.Printf("Failed to delete server IP from dynamodb: %v", err)
						statusMessage = "Failed to delete server IP"
					} else {
						statusMessage = "Server IP deleted"
					}
				}
			} else {
				serverIP := strings.TrimSpace(values.Get("server_ip"))
				if serverIP == "" {
					statusMessage = "Server IP is required"
				} else {
					err = upsertServerIPRecord(ctx, serverIpTable, subject, serverIP)
					if err != nil {
						log.Printf("Failed to store server IP into dynamodb: %v", err)
						statusMessage = "Failed to save server IP"
					} else {
						statusMessage = "Server IP saved"
					}
				}
			}
		}
	}

	if clientIP != "" {
		err = upsertClientIPRecord(ctx, clientIpTable, subject, clientIP)
		if err != nil {
			log.Printf("Failed to store client data into dynamodb: %v", err)
		}
	}

	serverIPs, err = getServerIPs(ctx, serverIpTable, subject)
	if err != nil {
		log.Printf("Failed to read server IPs from dynamodb: %v", err)
		if statusMessage == "" {
			statusMessage = "Failed to load saved server IPs"
		}
		serverIPs = []string{}
	}

	serverIPListHTML := "<p>No server IPs saved yet.</p>"
	if len(serverIPs) > 0 {
		var b strings.Builder
		b.WriteString("<ul>")
		for _, ip := range serverIPs {
			escapedIP := html.EscapeString(ip)
			b.WriteString("<li>")
			b.WriteString(escapedIP)
			b.WriteString("<form style=\"display:inline\" action=\"/iot-provision\" method=\"GET\">")
			b.WriteString("<input type=\"hidden\" name=\"server_ip\" value=\"")
			b.WriteString(escapedIP)
			b.WriteString("\" />")
			b.WriteString("<button type=\"submit\">Download IoT credentials</button></form>")

			b.WriteString("<form style=\"display:inline\" action=\"/iot-ping\" method=\"GET\">")
			b.WriteString("<input type=\"hidden\" name=\"server_ip\" value=\"")
			b.WriteString(escapedIP)
			b.WriteString("\" />")
			b.WriteString("<button type=\"submit\">Ping</button></form>")

			b.WriteString("<form style=\"display:inline\" action=\"/\" method=\"POST\">")
			b.WriteString("<input type=\"hidden\" name=\"action\" value=\"delete\" />")
			b.WriteString("<input type=\"hidden\" name=\"delete_ip\" value=\"")
			b.WriteString(escapedIP)
			b.WriteString("\" />")
			b.WriteString("<button type=\"submit\">Delete</button></form></li>")
		}
		b.WriteString("</ul>")
		serverIPListHTML = b.String()
	}

	// Simulated Business Logic for user resource
	body := fmt.Sprintf(`
        <html>
		<head><title>AWS Port Knock service Dashboard</title></head>
        <body>
            <h1>Welcome, %s</h1>
            <p>User Sub: %s</p>
            <p>Your IP Address: %s</p>
			<p>%s</p>
			<h2>Saved server IPs</h2>
			%s
			<form action="/" method="POST">
	            <input type="hidden" name="action" value="add" />
	            <label for="server_ip">Your server IP</label>
	            <input id="server_ip" name="server_ip" type="text" placeholder="203.0.113.10" required />
	            <button type="submit">Save server IP</button>
	        </form>
            <form action="/logout" method="POST">
            	<button type="submit">Logout</button>
            </form>
        </body>
        </html>
	`, email, subject, clientIP, statusMessage, serverIPListHTML)

	return events.APIGatewayV2HTTPResponse{
		StatusCode: 200,
		Headers: map[string]string{
			"Content-Type": "text/html",
		},
		Body: body,
	}, nil
}

func main() {
	// Let's start the lambda handler
	if os.Getenv("AWS_LAMBDA_RUNTIME_API") == "" {
		log.Println("Not running inside AWS Lambda environment")
	}
	lambda.Start(handler)
}
