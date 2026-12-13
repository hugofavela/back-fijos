package receipt

import "math"

// Receipt represents the structured data extracted from a purchase receipt image.
type Receipt struct {
	IsReceipt    bool            `json:"is_receipt"`
	DocumentType string          `json:"document_type"`
	Language     *string         `json:"language"`
	Category     string          `json:"category"`
	Merchant     Merchant        `json:"merchant"`
	Transaction  Transaction     `json:"transaction"`
	Currency     *string         `json:"currency"`
	Items        []LineItem      `json:"items"`
	Taxes        []TaxBreakdown  `json:"taxes"`
	Totals       Totals          `json:"totals"`
	Payment      Payment         `json:"payment"`
	Confidence   Confidence      `json:"confidence"`
	Validation   *MathValidation `json:"validation,omitempty"`
}

// Merchant holds store/vendor details printed on the receipt.
type Merchant struct {
	Name       *string `json:"name"`
	LegalName  *string `json:"legal_name"`
	TaxID      *string `json:"tax_id"`
	Branch     *string `json:"branch"`
	Address    *string `json:"address"`
	City       *string `json:"city"`
	State      *string `json:"state"`
	PostalCode *string `json:"postal_code"`
	Country    *string `json:"country"`
	Phone      *string `json:"phone"`
	Website    *string `json:"website"`
}

// Transaction holds date, time, and point-of-sale reference metadata.
type Transaction struct {
	Date          *string `json:"date"`
	Time          *string `json:"time"`
	ReceiptNumber *string `json:"receipt_number"`
	OrderNumber   *string `json:"order_number"`
	RegisterID    *string `json:"register_id"`
	Cashier       *string `json:"cashier"`
}

// LineItem represents a single purchased product or service line.
type LineItem struct {
	Name       string   `json:"name"`
	RawText    *string  `json:"raw_text"`
	SKU        *string  `json:"sku"`
	Category   *string  `json:"category"`
	Quantity   float64  `json:"quantity"`
	Unit       *string  `json:"unit"`
	UnitPrice  *float64 `json:"unit_price"`
	Discount   *float64 `json:"discount"`
	TaxRate    *float64 `json:"tax_rate"`
	TaxAmount  *float64 `json:"tax_amount"`
	TotalPrice *float64 `json:"total_price"`
}

// TaxBreakdown represents an individual tax line (e.g., VAT, IVA, IEPS, Sales Tax).
type TaxBreakdown struct {
	Name        string   `json:"name"`
	Rate        *float64 `json:"rate"`
	TaxableBase *float64 `json:"taxable_base"`
	Amount      float64  `json:"amount"`
}

// Totals holds monetary summary fields from the receipt.
type Totals struct {
	Subtotal      *float64 `json:"subtotal"`
	DiscountTotal *float64 `json:"discount_total"`
	TaxTotal      *float64 `json:"tax_total"`
	Tip           *float64 `json:"tip"`
	ServiceCharge *float64 `json:"service_charge"`
	Rounding      *float64 `json:"rounding"`
	Total         *float64 `json:"total"`
	ItemCount     *int     `json:"item_count"`
}

// Payment holds payment method and tender details.
type Payment struct {
	Method            *string  `json:"method"`
	CardBrand         *string  `json:"card_brand"`
	CardLast4         *string  `json:"card_last4"`
	AuthorizationCode *string  `json:"authorization_code"`
	AmountTendered    *float64 `json:"amount_tendered"`
	ChangeDue         *float64 `json:"change_due"`
}

// Confidence summarizes extraction quality and potential issues.
type Confidence struct {
	Overall      float64  `json:"overall"`
	ImageQuality string   `json:"image_quality"`
	Warnings     []string `json:"warnings"`
}

// MathValidation is computed deterministically by the backend to help frontends
// detect OCR discrepancies or tax-inclusive pricing.
type MathValidation struct {
	ItemsSum         float64  `json:"items_sum"`
	MatchesTotal     *bool    `json:"matches_total"`
	TotalDiscrepancy *float64 `json:"total_discrepancy"`
}

// ComputeValidation calculates deterministic arithmetic checks on extracted totals.
func (r *Receipt) ComputeValidation() {
	if r == nil {
		return
	}
	if r.Items == nil {
		r.Items = []LineItem{}
	}
	if r.Taxes == nil {
		r.Taxes = []TaxBreakdown{}
	}
	if r.Confidence.Warnings == nil {
		r.Confidence.Warnings = []string{}
	}

	var itemsSum, lineDiscounts float64
	complete := len(r.Items) > 0
	for _, it := range r.Items {
		if it.TotalPrice == nil {
			complete = false
			continue
		}
		itemsSum += round2(*it.TotalPrice)
		lineDiscounts += round2(derefFloat(it.Discount))
	}
	itemsSum = round2(itemsSum)

	val := &MathValidation{
		ItemsSum: itemsSum,
	}

	if r.Totals.Total != nil {
		total := round2(*r.Totals.Total)
		// Check both tax-exclusive formula (subtotal + tax + tip + service - discount + rounding)
		// and tax-inclusive formula (items_sum + tip + service - discount + rounding).
		var bestDiff float64
		hasCandidate := false

		tip := derefFloat(r.Totals.Tip)
		svc := derefFloat(r.Totals.ServiceCharge)
		disc := derefFloat(r.Totals.DiscountTotal)
		if r.Totals.DiscountTotal == nil {
			disc = lineDiscounts
		}
		rounding := derefFloat(r.Totals.Rounding)
		tax := derefFloat(r.Totals.TaxTotal)
		if r.Totals.TaxTotal == nil {
			for _, line := range r.Taxes {
				tax += line.Amount
			}
		}

		// A printed subtotal cannot vouch for missing or misread lines.
		// Line totals may already include discounts and/or tax.
		var candidates []float64
		if complete {
			net := itemsSum + tip + svc + rounding
			candidates = append(candidates, net, net+tax, net-disc, net+tax-disc)
		} else if len(r.Items) == 0 && r.Totals.Subtotal != nil {
			base := *r.Totals.Subtotal + tip + svc + rounding
			candidates = append(candidates, base, base+tax, base-disc, base+tax-disc)
		}

		for _, c := range candidates {
			diff := round2(total - round2(c))
			if !hasCandidate || math.Abs(diff) < math.Abs(bestDiff) {
				bestDiff = diff
				hasCandidate = true
			}
		}

		if hasCandidate {
			matches := math.Abs(bestDiff) <= 0.02
			val.MatchesTotal = &matches
			val.TotalDiscrepancy = &bestDiff
		}
	}

	r.Validation = val
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
