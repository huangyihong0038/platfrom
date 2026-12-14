// This file defines the balance response used by provider health checks.

package model

type BalanceResponse struct {
	Available *bool `json:"is_available"`
}
