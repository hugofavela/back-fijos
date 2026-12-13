package firebaseaccess

import (
	"context"
	"fmt"

	"back-fijos/internal/receipt"
	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Result struct {
	Status  string   `json:"status"`
	ID      string   `json:"expenseId"`
	Concept string   `json:"concept,omitempty"`
	Amount  *float64 `json:"amount"`
	Date    string   `json:"date,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
	Message string   `json:"message"`
}

func (a *Access) index(uid, identity string) *firestore.DocumentRef {
	return a.db.Collection("receipt_index").Doc(digest(uid + "\x00" + identity))
}

// Stale references after a user deletion do not prevent reimport.
func (a *Access) lookup(get func(*firestore.DocumentRef) (*firestore.DocumentSnapshot, error), uid, identity string) (string, error) {
	doc, err := get(a.index(uid, identity))
	if status.Code(err) == codes.NotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id, _ := doc.Data()["expenseId"].(string)
	if id == "" {
		return "", nil
	}
	expense, err := get(a.db.Collection("general_expenses").Doc(id))
	if status.Code(err) == codes.NotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if expense.Data()["userId"] != uid {
		return "", nil
	}
	return id, nil
}

func (a *Access) Existing(ctx context.Context, uid, photo string) (string, error) {
	return a.lookup(func(ref *firestore.DocumentRef) (*firestore.DocumentSnapshot, error) { return ref.Get(ctx) }, uid, photo)
}

func Duplicate(id string) Result {
	return Result{Status: "duplicate", ID: id, Message: "Este ticket ya estaba registrado."}
}

// Recheck both fingerprints in the same transaction as the expense and history.
// Concurrent uploads may finish OCR together, but only one can register a sale.
func (a *Access) Save(ctx context.Context, caller Caller, e receipt.Expense, photo, folio string) (Result, error) {
	e.UID = caller.UID
	if caller.KeyID != "" {
		e.Source = "integration"
		e.Integration = caller.Name
	}
	ref := a.db.Collection("general_expenses").NewDoc()
	history := a.db.Collection("expense_history").NewDoc()
	identities := []string{photo}
	if folio != "" {
		identities = append(identities, "folio:"+folio)
	}
	var result Result
	err := a.db.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		if caller.KeyID != "" {
			key, err := tx.Get(a.db.Collection("integration_keys").Doc(caller.KeyID))
			if status.Code(err) == codes.NotFound {
				return ErrKey
			}
			if err != nil {
				return err
			}
			if key.Data()["userId"] != e.UID {
				return ErrKey
			}
		}
		for _, identity := range identities {
			id, err := a.lookup(tx.Get, e.UID, identity)
			if err != nil {
				return err
			}
			if id != "" {
				result = Duplicate(id)
				return nil
			}
		}
		result = Result{Status: "saved", ID: ref.ID, Concept: e.Concept, Amount: e.Amount, Date: e.Date, Reasons: e.Reasons, Message: "Gasto registrado · " + e.Concept}
		if e.Status == "needs_review" {
			result.Status = "needs_review"
			result.Message = "Pendiente de revisión · " + e.Concept + " · " + e.Reasons[0]
		} else if e.Amount != nil {
			result.Message += fmt.Sprintf(" · $%.2f", *e.Amount)
		}
		if err := tx.Create(ref, e); err != nil {
			return err
		}
		event := map[string]any{"userId": e.UID, "expenseId": ref.ID, "expenseName": e.Concept, "action": "GENERAL_EXPENSE_CREATED", "date": e.Created, "details": result.Message, "amount": e.Amount}
		if err := tx.Create(history, event); err != nil {
			return err
		}
		for _, identity := range identities {
			if err := tx.Set(a.index(e.UID, identity), map[string]any{"expenseId": ref.ID}); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}
