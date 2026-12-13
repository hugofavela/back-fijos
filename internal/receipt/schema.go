package receipt

import "encoding/json"

// StrictJSONSchema returns the OpenAI/OpenRouter strict JSON schema definition
// used in response_format to guarantee structured, frontend-ready output.
var StrictJSONSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": [
    "is_receipt",
    "document_type",
    "language",
    "category",
    "merchant",
    "transaction",
    "currency",
    "items",
    "taxes",
    "totals",
    "payment",
    "confidence"
  ],
  "properties": {
    "is_receipt": {
      "type": "boolean",
      "description": "True if the image is a purchase receipt, ticket, bill, or invoice; false otherwise."
    },
    "document_type": {
      "type": "string",
      "enum": ["receipt", "invoice", "ticket", "bill", "other"],
      "description": "Type of purchase document."
    },
    "language": {
      "type": ["string", "null"],
      "description": "ISO 639-1 two-letter language code of the receipt text (e.g., es, en)."
    },
    "category": {
      "type": "string",
      "enum": [
        "groceries",
        "restaurant",
        "cafe",
        "pharmacy",
        "fuel",
        "retail",
        "electronics",
        "transport",
        "utilities",
        "entertainment",
        "health",
        "hardware",
        "services",
        "other"
      ],
      "description": "Primary expense category inferred from merchant and items."
    },
    "merchant": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "name",
        "legal_name",
        "tax_id",
        "branch",
        "address",
        "city",
        "state",
        "postal_code",
        "country",
        "phone",
        "website"
      ],
      "properties": {
        "name": { "type": ["string", "null"], "description": "Merchant trade or store name." },
        "legal_name": { "type": ["string", "null"], "description": "Legal entity name if printed separately." },
        "tax_id": { "type": ["string", "null"], "description": "Tax identifier such as RFC, VAT, NIF, or EIN." },
        "branch": { "type": ["string", "null"], "description": "Branch name or store number." },
        "address": { "type": ["string", "null"], "description": "Street address of the merchant." },
        "city": { "type": ["string", "null"] },
        "state": { "type": ["string", "null"] },
        "postal_code": { "type": ["string", "null"] },
        "country": { "type": ["string", "null"], "description": "ISO 3166-1 alpha-2 country code if determinable (e.g., MX, US, ES)." },
        "phone": { "type": ["string", "null"] },
        "website": { "type": ["string", "null"] }
      }
    },
    "transaction": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "date",
        "time",
        "receipt_number",
        "order_number",
        "register_id",
        "cashier"
      ],
      "properties": {
        "date": { "type": ["string", "null"], "description": "Transaction date formatted as YYYY-MM-DD." },
        "time": { "type": ["string", "null"], "description": "Transaction time in 24-hour format HH:MM:SS or HH:MM." },
        "receipt_number": { "type": ["string", "null"], "description": "Receipt, folio, ticket, or invoice number." },
        "order_number": { "type": ["string", "null"], "description": "Order or reference number if distinct from receipt number." },
        "register_id": { "type": ["string", "null"], "description": "POS register or terminal identifier." },
        "cashier": { "type": ["string", "null"], "description": "Cashier or server name/ID." }
      }
    },
    "currency": {
      "type": ["string", "null"],
      "description": "ISO 4217 three-letter currency code (e.g., MXN, USD, EUR)."
    },
    "items": {
      "type": "array",
      "description": "Purchased line items in order of appearance.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": [
          "name",
          "raw_text",
          "sku",
          "category",
          "quantity",
          "unit",
          "unit_price",
          "discount",
          "tax_rate",
          "tax_amount",
          "total_price"
        ],
        "properties": {
          "name": { "type": "string", "description": "Printed product name in the original language, never translated." },
          "raw_text": { "type": ["string", "null"], "description": "Exact text printed on the receipt line if abbreviated." },
          "sku": { "type": ["string", "null"], "description": "Barcode, PLU, or SKU code if present." },
          "category": { "type": ["string", "null"], "description": "Short item subcategory (e.g., beverage, dairy, snack, service)." },
          "quantity": { "type": "number", "description": "Quantity purchased; default to 1 if omitted." },
          "unit": { "type": ["string", "null"], "description": "Unit of measure (e.g., unit, kg, g, l, lb, pack)." },
          "unit_price": { "type": ["number", "null"], "description": "Price per unit in receipt currency." },
          "discount": { "type": ["number", "null"], "description": "Positive discount amount applied to this item if any." },
          "tax_rate": { "type": ["number", "null"], "description": "Tax percentage applied to this item (e.g., 16 for 16%)." },
          "tax_amount": { "type": ["number", "null"], "description": "Tax monetary amount for this item if shown." },
          "total_price": { "type": ["number", "null"], "description": "Final total price for this line item." }
        }
      }
    },
    "taxes": {
      "type": "array",
      "description": "Breakdown of taxes shown on the receipt.",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["name", "rate", "taxable_base", "amount"],
        "properties": {
          "name": { "type": "string", "description": "Tax label (e.g., IVA, IEPS, VAT, Sales Tax)." },
          "rate": { "type": ["number", "null"], "description": "Tax percentage rate (e.g., 16.0)." },
          "taxable_base": { "type": ["number", "null"], "description": "Taxable subtotal if shown." },
          "amount": { "type": "number", "description": "Tax amount charged." }
        }
      }
    },
    "totals": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "subtotal",
        "discount_total",
        "tax_total",
        "tip",
        "service_charge",
        "rounding",
        "total",
        "item_count"
      ],
      "properties": {
        "subtotal": { "type": ["number", "null"], "description": "Subtotal before tax/tip/discounts if printed." },
        "discount_total": { "type": ["number", "null"], "description": "Total discount or savings as a positive number." },
        "tax_total": { "type": ["number", "null"], "description": "Total tax amount." },
        "tip": { "type": ["number", "null"], "description": "Tip or gratuity amount." },
        "service_charge": { "type": ["number", "null"], "description": "Service, delivery, or handling fee." },
        "rounding": { "type": ["number", "null"], "description": "Rounding adjustment (positive or negative)." },
        "total": { "type": ["number", "null"], "description": "Grand total amount paid." },
        "item_count": { "type": ["integer", "null"], "description": "Total count of items/articles printed on the receipt." }
      }
    },
    "payment": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "method",
        "card_brand",
        "card_last4",
        "authorization_code",
        "amount_tendered",
        "change_due"
      ],
      "properties": {
        "method": {
          "type": ["string", "null"],
          "enum": ["cash", "credit_card", "debit_card", "digital_wallet", "bank_transfer", "voucher", "mixed", "other", null],
          "description": "Primary payment method."
        },
        "card_brand": { "type": ["string", "null"], "description": "Card network (e.g., Visa, Mastercard, Amex)." },
        "card_last4": { "type": ["string", "null"], "description": "Last 4 digits of payment card." },
        "authorization_code": { "type": ["string", "null"], "description": "Payment authorization or approval code." },
        "amount_tendered": { "type": ["number", "null"], "description": "Amount paid/tendered by customer." },
        "change_due": { "type": ["number", "null"], "description": "Change returned to customer." }
      }
    },
    "confidence": {
      "type": "object",
      "additionalProperties": false,
      "required": ["overall", "image_quality", "warnings"],
      "properties": {
        "overall": { "type": "number", "description": "Overall extraction confidence from 0.0 to 1.0." },
        "image_quality": {
          "type": "string",
          "enum": ["high", "medium", "low"],
          "description": "Visual legibility of the receipt image."
        },
        "warnings": {
          "type": "array",
          "items": { "type": "string" },
          "description": "Any unreadable regions, cut-off lines, ambiguity, or math discrepancies."
        }
      }
    }
  }
}`)
