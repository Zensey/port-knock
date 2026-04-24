package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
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

	if clientIP != "" {
		timestamp := time.Now().UTC().Format(time.RFC3339Nano)
		clientIpTable := os.Getenv("CLIENT_IP_TABLE_NAME")
		if clientIpTable != "" {
			cfg, err := config.LoadDefaultConfig(ctx)
			if err == nil {
				svc := dynamodb.NewFromConfig(cfg)
				_, err = svc.PutItem(ctx, &dynamodb.PutItemInput{
					TableName: &clientIpTable,
					Item: map[string]types.AttributeValue{
						"clientID":  &types.AttributeValueMemberS{Value: subject},
						"ip":        &types.AttributeValueMemberS{Value: clientIP},
						"timestamp": &types.AttributeValueMemberS{Value: timestamp},
					},
				})
				if err != nil {
					log.Printf("Failed to put client IP into dynamodb: %v", err)
				}
			}
		}
	}

	// Simulated Business Logic for user resource
	body := fmt.Sprintf(`
        <html>
		<head><title>AWS Port Knock service Dashboard</title></head>
        <body>
            <h1>Welcome, %s</h1>
            <p>Your authentication was successful! User Sub: %s</p>
            <p>Your IP Address: %s</p>
            <form action="/logout" method="POST">
            	<button type="submit">Logout</button>
            </form>
        </body>
        </html>
    `, email, subject, clientIP)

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
