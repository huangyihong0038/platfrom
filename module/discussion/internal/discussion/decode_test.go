// This file tests lenient decoding of discussion model output.

package discussion

import (
	"testing"
)

func TestDecodeControllerReplyAcceptsArrayFields(t *testing.T) {
	body := `{"summary":"s","disputes":[],"modules":[{"name":"m","responsibility":"r","interfaces":["GET /api/orders"],"depends_on":["user"]}],"tech_choices":[],"open_issues":[]}`
	reply, err := decodeControllerReply(body)
	if err != nil {
		t.Fatalf("decodeControllerReply() error = %v", err)
	}
	if got := reply.Modules[0].Interfaces; len(got) != 1 || got[0] != "GET /api/orders" {
		t.Fatalf("Interfaces = %v, want [GET /api/orders]", got)
	}
	if got := reply.Modules[0].DependsOn; len(got) != 1 || got[0] != "user" {
		t.Fatalf("DependsOn = %v, want [user]", got)
	}
}

func TestDecodeControllerReplyCoercesStringFields(t *testing.T) {
	body := `{"summary":"s","disputes":[{"topic":"t","positions":"p","reason":"r"}],"modules":[{"name":"m","responsibility":"r","interfaces":"GET /api/orders","depends_on":"user"}],"tech_choices":[{"topic":"t","chosen":"c","reason":"r","alternatives":"a","risks":"k"}],"open_issues":[{"topic":"t","positions":"p","reason":"r"}]}`
	reply, err := decodeControllerReply(body)
	if err != nil {
		t.Fatalf("decodeControllerReply() error = %v", err)
	}
	if got := reply.Modules[0].Interfaces; len(got) != 1 || got[0] != "GET /api/orders" {
		t.Fatalf("Interfaces = %v, want [GET /api/orders]", got)
	}
	if got := reply.Modules[0].DependsOn; len(got) != 1 || got[0] != "user" {
		t.Fatalf("DependsOn = %v, want [user]", got)
	}
	if got := reply.Disputes[0].Positions; len(got) != 1 || got[0] != "p" {
		t.Fatalf("Disputes[0].Positions = %v, want [p]", got)
	}
	if got := reply.TechChoices[0].Alternatives; len(got) != 1 || got[0] != "a" {
		t.Fatalf("Alternatives = %v, want [a]", got)
	}
	if got := reply.TechChoices[0].Risks; len(got) != 1 || got[0] != "k" {
		t.Fatalf("Risks = %v, want [k]", got)
	}
	if got := reply.OpenIssues[0].Positions; len(got) != 1 || got[0] != "p" {
		t.Fatalf("OpenIssues[0].Positions = %v, want [p]", got)
	}
}

func TestDecodeControllerReplyKeepsMissingArraysNil(t *testing.T) {
	body := `{"summary":"s"}`
	reply, err := decodeControllerReply(body)
	if err != nil {
		t.Fatalf("decodeControllerReply() error = %v", err)
	}
	if reply.Disputes != nil || reply.Modules != nil || reply.TechChoices != nil || reply.OpenIssues != nil {
		t.Fatalf("expected nil arrays, got %+v", reply)
	}
}

func TestDecodeControllerReplyRejectsInvalidTypes(t *testing.T) {
	body := `{"summary":"s","disputes":[],"modules":[{"name":"m","responsibility":"r","interfaces":{"a":"b"},"depends_on":[]}],"tech_choices":[],"open_issues":[]}`
	if _, err := decodeControllerReply(body); err == nil {
		t.Fatal("decodeControllerReply() error = nil, want error for object interfaces")
	}
}

func TestDecodeControllerReplyRejectsInvalidJSON(t *testing.T) {
	if _, err := decodeControllerReply(`{"summary":`); err == nil {
		t.Fatal("decodeControllerReply() error = nil, want error for invalid JSON")
	}
}
