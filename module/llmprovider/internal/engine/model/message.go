// This file defines the text message format accepted by chat engines.

package model

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
