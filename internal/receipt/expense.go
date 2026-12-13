package receipt

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// Expense is the allowlist for Firestore. It excludes images, raw model
// responses, tax IDs, card details and authorization codes.
type Expense struct {
	UID         string           `firestore:"userId"`
	Concept     string           `firestore:"concept"`
	Amount      *float64         `firestore:"amount"`
	Category    string           `firestore:"category"`
	Method      string           `firestore:"paymentMethod"`
	Date        string           `firestore:"date"`
	Time        string           `firestore:"time"`
	Store       string           `firestore:"store"`
	Location    string           `firestore:"storeLocation"`
	Created     int64            `firestore:"createdAt"`
	Products    []map[string]any `firestore:"products"`
	Details     map[string]any   `firestore:"receiptDetails"`
	Source      string           `firestore:"source"`
	Integration string           `firestore:"integrationName,omitempty"`
	Status      string           `firestore:"reviewStatus"`
	Reasons     []string         `firestore:"reviewReasons"`
}

var categories = map[string]string{
	"groceries": "Supermercado", "restaurant": "Comida", "cafe": "Comida", "pharmacy": "Salud", "health": "Salud", "fuel": "Gasolina", "retail": "Tiendas", "electronics": "Compras", "transport": "Transporte", "utilities": "Hogar", "hardware": "Hogar", "entertainment": "Entretenimiento",
}
var methods = map[string]string{
	"cash": "Efectivo", "credit_card": "Tarjeta de crédito", "debit_card": "Tarjeta de débito", "bank_transfer": "Transferencia", "digital_wallet": "Billetera digital", "voucher": "Vale", "mixed": "Pago mixto", "other": "Otro",
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n])
	}
	return s
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return clip(*s, 200)
}

func money(v *float64) *float64 {
	if v == nil || *v < 0 || *v > 1e9 {
		return nil
	}
	n := round2(*v)
	return &n
}

func (r *Receipt) Details() map[string]any {
	t := r.Totals
	details := map[string]any{"subtotal": t.Subtotal, "taxTotal": t.TaxTotal, "discountTotal": t.DiscountTotal,
		"tip": t.Tip, "serviceCharge": t.ServiceCharge, "rounding": t.Rounding, "currency": strings.ToUpper(clip(value(r.Currency), 3)),
		"receiptNumber": value(r.Transaction.ReceiptNumber), "confidence": r.Confidence.Overall, "imageQuality": clip(r.Confidence.ImageQuality, 12)}
	if v := r.Validation; v != nil {
		details["itemsSum"] = v.ItemsSum
		details["matchesTotal"] = v.MatchesTotal
		details["discrepancy"] = v.TotalDiscrepancy
	}
	taxes := make([]map[string]any, 0)
	for _, x := range r.Taxes[:min(len(r.Taxes), 30)] {
		taxes = append(taxes, map[string]any{"name": clip(x.Name, 64), "rate": x.Rate, "amount": x.Amount, "taxableBase": x.TaxableBase})
	}
	details["taxes"] = taxes
	return details
}

func (r *Receipt) Expense(now time.Time) Expense {
	r.ComputeValidation()
	e := Expense{Created: now.UnixMilli(), Source: "scan", Status: "confirmed", Reasons: []string{},
		Amount: money(r.Totals.Total), Method: methods[value(r.Payment.Method)], Category: categories[r.Category],
		Store: value(r.Merchant.Name), Details: r.Details(), Products: []map[string]any{}}
	warn := func(s string) { e.Reasons = append(e.Reasons, s); e.Status = "needs_review" }
	if e.Category == "" {
		e.Category = "Otros"
	}
	if e.Store == "" {
		e.Store = value(r.Merchant.LegalName)
	}
	e.Concept = e.Store
	if e.Concept == "" {
		e.Concept = "Ticket sin comercio"
		warn("Falta el comercio.")
	}
	var parts []string
	for _, p := range []*string{r.Merchant.Branch, r.Merchant.Address, r.Merchant.City, r.Merchant.State} {
		if v := value(p); v != "" {
			parts = append(parts, v)
		}
	}
	e.Location = strings.Join(parts, ", ")
	e.Date = value(r.Transaction.Date)
	date, err := time.Parse(time.DateOnly, e.Date)
	if err != nil || date.Year() < 1900 {
		e.Date = now.Format(time.DateOnly)
		warn("Fecha ilegible. Se usó la fecha de registro.")
	} else if e.Date > now.Format(time.DateOnly) {
		warn("La fecha del ticket es futura.")
	}
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.Parse(layout, value(r.Transaction.Time)); err == nil {
			e.Time = t.Format("15:04")
			break
		}
	}
	if e.Amount == nil || *e.Amount <= 0 {
		e.Amount = nil
		warn("Falta el total.")
	}
	if e.Method == "" || e.Method == "Otro" {
		e.Method = ""
		warn("Confirma el método de pago.")
	}
	if c := strings.ToUpper(value(r.Currency)); c != "" && c != "MXN" {
		warn("Importes en " + clip(c, 3) + ". Revisa la conversión a MXN.")
	}
	if r.Confidence.Overall < 0.85 || r.Confidence.Overall > 1 || r.Confidence.ImageQuality == "low" || len(r.Confidence.Warnings) > 0 {
		warn("La lectura del ticket tiene datos dudosos.")
	}
	if v := r.Validation; v.MatchesTotal != nil && !*v.MatchesTotal {
		warn(fmt.Sprintf("Diferencia de %.2f en el total. Revisa precios y descuentos.", math.Abs(*v.TotalDiscrepancy)))
	}
	if len(r.Items) > 200 {
		warn("Solo se incluyeron los primeros 200 productos.")
	}
	uncertain := len(r.Items) == 0
	for _, i := range r.Items[:min(200, len(r.Items))] {
		name := clip(i.Name, 250)
		if name == "" {
			name = value(i.RawText)
		}
		if name == "" {
			uncertain = true
			continue
		}
		price := money(i.TotalPrice)
		if price == nil || i.Quantity <= 0 {
			uncertain = true
		}
		if i.UnitPrice != nil && price != nil {
			gross := round2(i.Quantity * *i.UnitPrice)
			if math.Abs(gross-*price) > 0.021 && math.Abs(gross-derefFloat(i.Discount)-*price) > 0.021 {
				uncertain = true
			}
		}
		e.Products = append(e.Products, map[string]any{"name": name, "price": price, "quantity": i.Quantity, "unit": value(i.Unit),
			"unitPrice": i.UnitPrice, "discount": i.Discount, "category": value(i.Category), "sku": value(i.SKU), "taxRate": i.TaxRate, "taxAmount": i.TaxAmount})
	}
	if uncertain {
		warn("Revisa las cantidades y precios de los productos.")
	}
	return e
}

// Only a reliable merchant/folio/date combination can collapse two different
// photos. A matching amount alone is common for unrelated purchases.
func (r *Receipt) BusinessID() string {
	store := value(r.Merchant.Name)
	folio := value(r.Transaction.ReceiptNumber)
	date := value(r.Transaction.Date)
	if _, err := time.Parse(time.DateOnly, date); err != nil || store == "" || folio == "" || r.Totals.Total == nil {
		return ""
	}
	return strings.ToUpper(fmt.Sprintf("%s|%s|%s|%s|%s|%.2f", store, value(r.Merchant.Branch), date, folio, value(r.Transaction.RegisterID), *r.Totals.Total))
}
