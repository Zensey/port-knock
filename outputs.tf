output "api_url" {
  description = "Invoke URL for the deployed HTTP API"
  value       = aws_apigatewayv2_stage.default.invoke_url
}

output "hello_endpoint" {
  description = "The full URL for the hello world endpoint"
  value       = "${aws_apigatewayv2_stage.default.invoke_url}/"
}
