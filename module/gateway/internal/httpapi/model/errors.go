// This file defines gateway errors and their HTTP response format.
package model

import "errors"

var (
	ErrInvalidConfig = errors.New("invalid gateway configuration")
	ErrInvalidJSON   = errors.New("request body must be a valid JSON object")
)

type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
