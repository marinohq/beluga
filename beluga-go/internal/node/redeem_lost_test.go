package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/marinohq/beluga/beluga-go/internal/discovery/invite"
	"github.com/marinohq/beluga/beluga-go/internal/wire"
)

// loseAnswer redeems uri with its inviter and drops the connection before INVITE_RESULT arrives, as a network change,
// a closed app or a dropped tor circuit can: the inviter has used the invite and stored the invitee, who never heard.
func loseAnswer(t *testing.T, invitee, inviter *Node, uri string) {
	t.Helper()
	inv, err := invite.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	s, err := invitee.openInvite(context.Background(), inv, false)
	if err != nil {
		t.Fatal(err)
	}
	env, err := wire.NewEnvelope(&wire.InviteRedeem{Secret: inv.Secret, Hints: invitee.Hints(), Name: ""})
	if err != nil {
		t.Fatal(err)
	}
	if err := wire.WriteMessage(s, env); err != nil {
		t.Fatal(err)
	}
	pub := invitee.id.PublicKey()
	for deadline := time.Now().Add(10 * time.Second); !inviter.store.IsContact(pub); {
		if time.Now().After(deadline) {
			t.Fatal("the inviter never took the redeem")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = s.(p2pStream).Reset() // the answer is lost
	disconnect(t, invitee, inviter)
}

// An invite whose answer was lost can be redeemed again by the same Beluga, so both sides end up with the contact. It
// stays one-time for everyone else.
func TestInviteAnswerLost(t *testing.T) {
	t.Parallel()
	a, b, c := newNode(t), newNode(t), newNode(t)
	uri, err := a.CreateInvite(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	loseAnswer(t, b, a, uri)
	if b.store.IsContact(a.id.PublicKey()) {
		t.Fatal("the invitee stored the contact without an answer")
	}
	if _, err := b.AddContact(context.Background(), uri, ""); err != nil {
		t.Fatalf("the same invitee trying again: %v", err)
	}
	if !b.store.IsContact(a.id.PublicKey()) {
		t.Fatal("the invitee has no contact after trying again")
	}
	if _, err := c.AddContact(context.Background(), uri, ""); !errors.Is(err, ErrUser) || errors.Is(err, ErrWaiting) {
		t.Fatalf("someone else redeeming the used invite: %v", err)
	}
	if a.store.IsContact(c.id.PublicKey()) {
		t.Fatal("someone else became a contact with a used invite")
	}
}
