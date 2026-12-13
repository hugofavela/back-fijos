package firebaseaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Only metadata leaves the server, except for the one-time creation response.
type Key struct {
	ID      string `json:"id" firestore:"-"`
	UID     string `json:"-" firestore:"userId"`
	Hash    string `json:"-" firestore:"hash"`
	Name    string `json:"name" firestore:"name"`
	Created int64  `json:"createdAt" firestore:"createdAt"`
	Used    int64  `json:"lastUsedAt" firestore:"lastUsedAt"`
}

type Caller struct {
	UID, KeyID, Name string
}

var ErrKey = errors.New("invalid integration key")
var ErrKeyLimit = errors.New("too many integration keys")
var keyID = regexp.MustCompile("^[A-Za-z0-9]{20}$")

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (a *Access) Keys(ctx context.Context, uid string) ([]Key, error) {
	docs, err := a.db.Collection("integration_keys").Where("userId", "==", uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	keys := make([]Key, 0, len(docs))
	for _, doc := range docs {
		var k Key
		if err := doc.DataTo(&k); err != nil {
			return nil, err
		}
		k.ID = doc.Ref.ID
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Created > keys[j].Created })
	return keys, nil
}

func (a *Access) NewKey(ctx context.Context, uid, name string) (Key, string, error) {
	col := a.db.Collection("integration_keys")
	ref := col.NewDoc()
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Key{}, "", err
	}
	token := "ff_" + ref.ID + "." + base64.RawURLEncoding.EncodeToString(secret)
	k := Key{ID: ref.ID, UID: uid, Hash: digest(token), Name: name, Created: time.Now().UnixMilli()}
	err := a.db.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		docs, err := tx.Documents(col.Where("userId", "==", uid).Limit(20)).GetAll()
		if err != nil {
			return err
		}
		if len(docs) >= 20 {
			return ErrKeyLimit
		}
		return tx.Create(ref, k)
	})
	if err != nil {
		return Key{}, "", err
	}
	return k, token, nil
}

func (a *Access) Revoke(ctx context.Context, uid, id string) error {
	if !keyID.MatchString(id) {
		return ErrKey
	}
	ref := a.db.Collection("integration_keys").Doc(id)
	return a.db.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		d, err := tx.Get(ref)
		if status.Code(err) == codes.NotFound {
			return ErrKey
		}
		if err != nil {
			return err
		}
		if d.Data()["userId"] != uid {
			return ErrKey
		}
		return tx.Delete(ref)
	})
}

func (a *Access) VerifyKey(ctx context.Context, token string) (Caller, error) {
	id, secret, ok := strings.Cut(strings.TrimPrefix(token, "ff_"), ".")
	if !ok || !keyID.MatchString(id) || len(secret) != 43 {
		return Caller{}, ErrKey
	}
	ref := a.db.Collection("integration_keys").Doc(id)
	doc, err := ref.Get(ctx)
	if status.Code(err) == codes.NotFound {
		return Caller{}, ErrKey
	}
	if err != nil {
		return Caller{}, verificationFailure("firestore_key_read", err)
	}
	var k Key
	if err := doc.DataTo(&k); err != nil {
		return Caller{}, verificationFailure("firestore_key_decode", err)
	}
	if k.UID == "" || subtle.ConstantTimeCompare([]byte(k.Hash), []byte(digest(token))) != 1 {
		return Caller{}, ErrKey
	}
	user, err := a.auth.GetUser(ctx, k.UID)
	if auth.IsUserNotFound(err) {
		return Caller{}, ErrKey
	}
	if err != nil {
		return Caller{}, verificationFailure("firebase_user_lookup", err)
	}
	if user.Disabled {
		return Caller{}, ErrKey
	}
	_, err = ref.Update(ctx, []firestore.Update{{Path: "lastUsedAt", Value: time.Now().UnixMilli()}})
	if status.Code(err) == codes.NotFound {
		return Caller{}, ErrKey
	}
	if err != nil {
		return Caller{}, verificationFailure("firestore_key_usage", err)
	}
	return Caller{UID: k.UID, KeyID: id, Name: k.Name}, nil
}
