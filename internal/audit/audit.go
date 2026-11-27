// Package audit is helm's append-only record of who changed what
// (docs/helm/operators.md#audit-log). A change and its entry are written
// in one transaction; nothing edits or deletes an entry.
package audit

import (
	"context"
	"time"
)

// Entry is one admin action. Before and After are the target's state
// around the change, already redacted: a secret appears only as Mask's
// "••••last4", never whole.
type Entry struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	OperatorID string    `json:"operatorId,omitempty"`
	TokenID    string    `json:"tokenId,omitempty"`
	IP         string    `json:"ip,omitempty"`
	UserAgent  string    `json:"userAgent,omitempty"`
	Action     string    `json:"action"` // policy.update, credential.replace, login.failed, …
	Target     string    `json:"target,omitempty"`
	Before     any       `json:"before,omitempty"`
	After      any       `json:"after,omitempty"`
	RequestID  string    `json:"requestId,omitempty"`
}

// Filter narrows a listing; zero fields match everything.
type Filter struct {
	OperatorID string
	Action     string
	Target     string
	Since      time.Time
	Limit      int
}

// Store appends and lists entries. Append joins the transaction its ctx
// carries, so a rolled-back change leaves no entry behind.
type Store interface {
	AppendAudit(ctx context.Context, e Entry) error
	ListAudit(ctx context.Context, f Filter) ([]Entry, error)
}

// Mask shows a secret the only way helm ever shows one.
func Mask(secret string) string {
	if len(secret) < 4 {
		return "••••"
	}
	return "••••" + secret[len(secret)-4:]
}
