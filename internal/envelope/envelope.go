// Package envelope defines the signed task envelope (SPEC §2) and the
// persistent acknowledgements (§2.3). Everything is plain data: an envelope
// never carries code, commands or paths.
package envelope

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Task states (SPEC §2.2, A2A semantics plus local states).
const (
	StateSubmitted     = "submitted"
	StateQueued        = "queued"
	StateWorking       = "working"
	StateCompleted     = "completed"
	StateFailed        = "failed"
	StateCanceled      = "canceled"
	StateRejected      = "rejected"
	StateInputRequired = "input-required"
	StateAwaitingHuman = "awaiting-human"
)

// Ack kinds (SPEC §2.3).
const (
	AckCustody = "custody"
	AckClaim   = "claim"
	AckClose   = "close"
)

// Envelope is the signed unit of work (SPEC §2.1).
type Envelope struct {
	TaskID         string `json:"task_id"`
	IdempotencyKey string `json:"idempotency_key"`
	From           string `json:"from"`
	To             string `json:"to"`
	Intent         string `json:"intent"`
	Topic          string `json:"topic"`
	ConversationID string `json:"conversation_id"`
	Seq            int    `json:"seq"`
	InReplyTo      string `json:"in_reply_to,omitempty"`
	Payload        string `json:"payload"`
	Room           string `json:"room,omitempty"`       // room this task belongs to (Phase 2)
	MeetingID      string `json:"meeting_id,omitempty"` // meeting this task belongs to (Phase 2)
	Classification string `json:"classification"`
	CreatedAt      string `json:"created_at"` // RFC3339 UTC
	ExpiresAt      string `json:"expires_at"` // RFC3339 UTC
	Signature      string `json:"signature"`  // base64 Ed25519, by From agent
}

// PayloadHash is the sha256 of the payload, part of the signed content.
func (e *Envelope) PayloadHash() string {
	h := sha256.Sum256([]byte(e.Payload))
	return hex.EncodeToString(h[:])
}

// Canonical returns the deterministic byte string that is signed (§2.5).
func (e *Envelope) Canonical() []byte {
	parts := []string{
		"aic-envelope-v1",
		e.TaskID, e.IdempotencyKey, e.From, e.To, e.Intent, e.Topic,
		e.ConversationID, fmt.Sprint(e.Seq), e.InReplyTo,
		e.PayloadHash(), e.Room, e.MeetingID, e.Classification, e.CreatedAt, e.ExpiresAt,
	}
	return []byte(strings.Join(parts, "\n"))
}

// Sign signs the envelope with the sender agent's private key.
func (e *Envelope) Sign(priv ed25519.PrivateKey) {
	e.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, e.Canonical()))
}

// Verify checks the signature against the sender's public key.
func (e *Envelope) Verify(pub ed25519.PublicKey) bool {
	sig, err := base64.StdEncoding.DecodeString(e.Signature)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(pub, e.Canonical(), sig)
}

// Expired reports whether the envelope is past its expiry at time now.
func (e *Envelope) Expired(now time.Time) bool {
	exp, err := time.Parse(time.RFC3339, e.ExpiresAt)
	if err != nil {
		return true
	}
	return now.After(exp)
}

// Ack is a persistent, signed acknowledgement (SPEC §2.3).
type Ack struct {
	AckID     string `json:"ack_id"`
	TaskID    string `json:"task_id"`
	Kind      string `json:"kind"` // custody | claim | close
	SignerID  string `json:"signer_id"`
	IsNode    bool   `json:"signer_is_node"`
	State     string `json:"state"` // state the task reached with this ack
	Result    string `json:"result,omitempty"`
	Reason    string `json:"reason,omitempty"`
	CreatedAt string `json:"created_at"`
	Signature string `json:"signature"` // base64 Ed25519, by signer (node or agent)
}

// Canonical returns the deterministic byte string that is signed.
func (a *Ack) Canonical() []byte {
	parts := []string{
		"aic-ack-v1",
		a.AckID, a.TaskID, a.Kind, a.SignerID, fmt.Sprint(a.IsNode),
		a.State, a.Result, a.Reason, a.CreatedAt,
	}
	return []byte(strings.Join(parts, "\n"))
}

// Sign signs the ack.
func (a *Ack) Sign(priv ed25519.PrivateKey) {
	a.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, a.Canonical()))
}

// Verify checks the ack signature.
func (a *Ack) Verify(pub ed25519.PublicKey) bool {
	sig, err := base64.StdEncoding.DecodeString(a.Signature)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(pub, a.Canonical(), sig)
}

// Key helpers ---------------------------------------------------------------

// GenerateKey creates a new Ed25519 key pair.
func GenerateKey() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(nil)
}

// EncodeKey renders a key as base64 (public) — private keys are stored the
// same way in key files for this minimal deployment.
func EncodeKey(k []byte) string { return base64.StdEncoding.EncodeToString(k) }

// DecodePub decodes a base64 public key.
func DecodePub(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid public key")
	}
	return ed25519.PublicKey(b), nil
}

// DecodePriv decodes a base64 private key.
func DecodePriv(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key")
	}
	return ed25519.PrivateKey(b), nil
}

// AgentActionSignature is what an agent signs to claim/renew/close a task via
// its local door (MCP/REST): it binds the agent to one action on one task.
func AgentActionSignature(priv ed25519.PrivateKey, action, taskID string) string {
	msg := []byte("aic-agent-action-v1\n" + action + "\n" + taskID)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
}

// VerifyAgentAction verifies an AgentActionSignature.
func VerifyAgentAction(pub ed25519.PublicKey, action, taskID, sigB64 string) bool {
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return false
	}
	msg := []byte("aic-agent-action-v1\n" + action + "\n" + taskID)
	return ed25519.Verify(pub, msg, sig)
}
