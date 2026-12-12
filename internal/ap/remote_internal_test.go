package ap

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseActor_EnforcesIdentityKeyAndSameOriginInbox(t *testing.T) {
	const actorID = "https://remote.example/ap/users/alice"

	prev := SetAllowPrivateAddresses(false)
	defer SetAllowPrivateAddresses(prev)

	cases := []struct {
		name    string
		json    string
		wantErr string
	}{
		{
			name: "valid actor with matching id, key, and same-host https inbox",
			json: `{"id":"` + actorID + `","inbox":"https://remote.example/ap/users/alice/inbox","publicKey":{"id":"` + actorID + `#main-key","owner":"` + actorID + `","publicKeyPem":"pem"}}`,
		},
		{
			name:    "mismatched actor id",
			json:    `{"id":"https://remote.example/ap/users/bob","inbox":"https://remote.example/inbox","publicKey":{"publicKeyPem":"pem"}}`,
			wantErr: "does not match",
		},
		{
			name:    "mismatched publicKey owner",
			json:    `{"id":"` + actorID + `","inbox":"https://remote.example/inbox","publicKey":{"id":"` + actorID + `#main-key","owner":"https://remote.example/ap/users/bob","publicKeyPem":"pem"}}`,
			wantErr: "owner",
		},
		{
			name:    "mismatched publicKey id",
			json:    `{"id":"` + actorID + `","inbox":"https://remote.example/inbox","publicKey":{"id":"https://remote.example/ap/users/alice-evil#main-key","owner":"` + actorID + `","publicKeyPem":"pem"}}`,
			wantErr: "publicKey id",
		},
		{
			name:    "cross-origin inbox reflection",
			json:    `{"id":"` + actorID + `","inbox":"https://victim.example/inbox","publicKey":{"id":"` + actorID + `#main-key","owner":"` + actorID + `","publicKeyPem":"pem"}}`,
			wantErr: "does not match actor host",
		},
		{
			name:    "plaintext http inbox refused in production",
			json:    `{"id":"` + actorID + `","inbox":"http://remote.example/inbox","publicKey":{"id":"` + actorID + `#main-key","owner":"` + actorID + `","publicKeyPem":"pem"}}`,
			wantErr: "must use https",
		},
		{
			name:    "different port inbox refused",
			json:    `{"id":"` + actorID + `","inbox":"https://remote.example:8443/inbox","publicKey":{"id":"` + actorID + `#main-key","owner":"` + actorID + `","publicKeyPem":"pem"}}`,
			wantErr: "does not match actor host",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actor, err := parseActor(actorID, []byte(tc.json))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				if actor.ID != actorID || actor.PublicKey != "pem" {
					t.Fatalf("unexpected actor: %+v", actor)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestActorCache_BoundedCapacityAndEviction(t *testing.T) {
	origMax := actorCacheMaxEntries
	origNow := timeNow
	actorCacheMaxEntries = 3
	t.Cleanup(func() {
		actorCacheMaxEntries = origMax
		timeNow = origNow
		ClearActorCache()
	})

	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	timeNow = func() time.Time { return now }

	restore := SetActorFetcher(func(_ context.Context, id string) (*RemoteActor, error) {
		return &RemoteActor{ID: id, Inbox: id + "/inbox", PublicKey: "pem"}, nil
	})
	defer func() { SetActorFetcher(restore) }()

	for i := 1; i <= 5; i++ {
		now = now.Add(time.Minute)
		id := fmt.Sprintf("https://remote.example/ap/users/u%d", i)
		if _, err := FetchActor(context.Background(), id); err != nil {
			t.Fatalf("FetchActor(%d): %v", i, err)
		}
		actorCacheMu.Lock()
		n := len(actorCache)
		actorCacheMu.Unlock()
		if n > actorCacheMaxEntries {
			t.Fatalf("cache size %d exceeded cap %d", n, actorCacheMaxEntries)
		}
	}

	// Oldest entries (u1, u2) must have been evicted; u3, u4, u5 retained.
	actorCacheMu.Lock()
	defer actorCacheMu.Unlock()
	if _, ok := actorCache["https://remote.example/ap/users/u1"]; ok {
		t.Error("expected oldest entry u1 to be evicted")
	}
	if _, ok := actorCache["https://remote.example/ap/users/u5"]; !ok {
		t.Error("expected newest entry u5 to remain cached")
	}
}
