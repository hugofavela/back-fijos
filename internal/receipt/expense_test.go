package receipt

import (
	"testing"
	"time"
)

func ptr[T any](s T) *T { return &s }

func TestValidatePrices(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sale  Receipt
		delta float64
	}{
		{"printed subtotal does not hide missing items", Receipt{Items: []LineItem{{TotalPrice: ptr(80.0)}}, Totals: Totals{Total: ptr(100.0), Subtotal: ptr(100.0)}}, 20},
		{"tax and discount already included", Receipt{Items: []LineItem{{TotalPrice: ptr(278.0)}}, Totals: Totals{Total: ptr(278.0), DiscountTotal: ptr(60.29), TaxTotal: ptr(12.0)}}, 0},
		{"line promotion and separate tax", Receipt{Items: []LineItem{{TotalPrice: ptr(110.0), Discount: ptr(10.0)}}, Taxes: []TaxBreakdown{{Amount: 16}}, Totals: Totals{Total: ptr(116.0)}}, 0},
		{"unprinted rounding remains visible", Receipt{Items: []LineItem{{TotalPrice: ptr(277.66)}}, Totals: Totals{Total: ptr(278.0)}}, 0.34},
		{"printed rounding", Receipt{Items: []LineItem{{TotalPrice: ptr(277.66)}}, Totals: Totals{Total: ptr(278.0), Rounding: ptr(0.34)}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.sale.ComputeValidation()
			v := tc.sale.Validation
			if v.TotalDiscrepancy == nil || *v.TotalDiscrepancy != tc.delta || *v.MatchesTotal != (tc.delta == 0) {
				t.Fatalf("unexpected validation %+v", v)
			}
		})
	}
}

func TestExpenseReview(t *testing.T) {
	now := time.Date(2026, 12, 12, 23, 59, 0, 0, time.FixedZone("local", -7*3600))
	r := Receipt{IsReceipt: true, Merchant: Merchant{Name: ptr("Abarrotes")}, Payment: Payment{Method: ptr("cash")},
		Category: "groceries", Items: []LineItem{{Name: "Leche", Quantity: 2, UnitPrice: ptr(25.0), TotalPrice: ptr(50.0)}},
		Transaction: Transaction{Date: ptr("2026-12-11"), ReceiptNumber: ptr("A123")}, Totals: Totals{Total: ptr(50.0)}, Confidence: Confidence{Overall: .97}}
	if e := r.Expense(now); e.Status != "confirmed" || e.Method != "Efectivo" || e.Category != "Supermercado" || r.BusinessID() == "" {
		t.Fatalf("valid ticket %+v", e)
	}
	r.Confidence.Overall = .5
	if r.Expense(now).Status != "needs_review" {
		t.Fatal("low confidence")
	}
	r.Confidence.Overall = .99
	r.Transaction.Date = ptr("2026-02-30")
	if e := r.Expense(now); e.Status != "needs_review" || e.Date != "2026-12-12" || r.BusinessID() != "" {
		t.Fatalf("date fallback %+v", e)
	}
	r.Transaction.Date = ptr("2026-12-11")
	r.Payment.Method = nil
	r.Totals.Total = nil
	r.Items[0].TotalPrice = nil
	if e := r.Expense(now); e.Status != "needs_review" || e.Amount != nil || e.Method != "" || len(e.Reasons) < 3 {
		t.Fatalf("incomplete ticket %+v", e)
	}
}
