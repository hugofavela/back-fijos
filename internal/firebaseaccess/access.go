// Package firebaseaccess authenticates scans and shares the original per-user
// quota with FijosFlow clients. No receipt images are persisted.
package firebaseaccess

import (
	"context"
	"errors"
	"google.golang.org/api/option"
	"os"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Access struct {
	auth  *auth.Client
	db    *firestore.Client
	limit int
}

func New(ctx context.Context, project, database string, limit int) (*Access, error) {
	var opts []option.ClientOption
	// External hosts can inject a service-account secret without writing a key file.
	if key := os.Getenv("FIREBASE_SERVICE_ACCOUNT_JSON"); key != "" && os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") == "" {
		opts = append(opts, option.WithAuthCredentialsJSON(option.ServiceAccount, []byte(key)))
	}
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: project}, opts...)
	if err != nil {
		return nil, err
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, err
	}
	db, err := app.FirestoreWithDatabaseID(ctx, database)
	if err != nil {
		return nil, err
	}
	return &Access{auth: client, db: db, limit: limit}, nil
}

func (a *Access) Close() error { return a.db.Close() }

// An empty UID denotes an invalid token. Verification outages are separate.
func (a *Access) Verify(ctx context.Context, idToken string) (string, error) {
	token, err := a.auth.VerifyIDTokenAndCheckRevoked(ctx, idToken)
	if auth.IsIDTokenInvalid(err) || auth.IsUserNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if strings.Contains(token.UID, "/") {
		return "", nil
	}
	return token.UID, nil
}

var errDailyLimit = errors.New("daily receipt limit reached")

type counter struct {
	Day   string `firestore:"day"`
	Count int    `firestore:"count"`
}

func (c counter) next(day string, limit int) (counter, error) {
	if c.Day != day {
		c = counter{Day: day}
	}
	if c.Count >= limit {
		return c, errDailyLimit
	}
	c.Count++
	return c, nil
}

func (a *Access) Reserve(ctx context.Context, uid string) (bool, error) {
	ref := a.db.Collection("receipt_quotas").Doc(uid)
	day := time.Now().UTC().Format(time.DateOnly)
	err := a.db.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		var current counter
		doc, err := tx.Get(ref)
		if err == nil {
			if err := doc.DataTo(&current); err != nil {
				return err
			}
		} else if status.Code(err) != codes.NotFound {
			return err
		}
		next, err := current.next(day, a.limit)
		if err != nil {
			return err
		}
		return tx.Set(ref, map[string]any{
			"day": next.Day, "count": next.Count, "updatedAt": firestore.ServerTimestamp,
		})
	})
	if errors.Is(err, errDailyLimit) {
		return false, nil
	}
	return err == nil, err
}
