# Agency FAQ

Source: provided by the agency. Each Q/A block below is one retrievable chunk.
The ingest step (`internal/faq/ingest.go`) parses these into `faq_chunks` rows.

## General

### Q: Which currency are prices shown in?
A: By default EUR (€). Currency conversion can be shown for reference using current exchange rates. Final charges are processed in the currency shown at checkout.

### Q: Do policies vary by supplier?
A: Yes. Airlines, hotels, and other suppliers have their own rules. The policies below are the agency defaults; the strictest applicable supplier rule prevails.

## Payments

### Q: What payment methods are accepted?
A: Visa, Mastercard, American Express, and PayPal for most bookings. Bank transfer may be available for itineraries booked ≥7 days before departure/check-in. We do not accept cash or cryptocurrency.

### Q: When is my card charged?
A: Typically your card is authorized at checkout and captured when the supplier confirms the reservation. Some hotel "pay at property" rates are charged by the hotel at check-in or check-out.

### Q: Is my payment secure?
A: Payments are processed via PCI-DSS compliant gateways. We never store full card numbers. Your bank may require 3-D Secure verification.

## Pricing & Commission

### Q: Is there an agency commission/service fee?
A: Yes. A 5% service fee applies to the pre-tax booking value unless otherwise stated. The fee is itemized at checkout and becomes non-refundable once a non-refundable supplier ticket/rate is issued.

### Q: Are taxes included?
A: Displayed prices include mandatory taxes/fees where required. Some local charges (e.g., resort or city taxes) may be collected by the property at check-in; these are shown before you confirm.

## Cancellations & Changes

### Q: Can I cancel my flight?
A: Many fares allow a 24-hour grace period after purchase if booked ≥7 days before departure. Outside this window, airline fare rules apply and may include fees or non-refundability.

### Q: Can I cancel my hotel?
A: Most flexible rates allow free cancellation up to 48–72 hours before check-in. Non-refundable/prepaid rates usually cannot be cancelled without penalty. Check the rate's policy before booking.

### Q: How do I change my booking?
A: Changes depend on supplier rules and availability. You may be charged a supplier change fee plus any fare/rate difference. The agency may apply a €15 service fee for voluntary changes.

### Q: What if the airline changes my schedule?
A: For significant schedule changes or cancellations by the airline, you're generally entitled to a rebooking at no extra cost or a refund/voucher per airline policy. Contact support for assistance.

## Refunds

### Q: How long do refunds take?
A: After approval: Card refunds 5–10 business days. PayPal 1–3 business days. Bank transfer 3–7 business days. Timing depends on your bank/provider.

### Q: Are service fees refundable?
A: Service fees are refundable only when the entire booking is cancelled within a free-cancellation window or when the supplier cancels and issues a full refund under their policy.

## Documentation & Visas

### Q: Who is responsible for visas and travel documents?
A: Travelers must hold valid passports, visas, health documents, and meet any transit requirements. The agency can provide general guidance but cannot guarantee entry permissions.

## Travel Insurance

### Q: Do you offer travel insurance?
A: Insurance may be offered at checkout via third-party providers. Coverage, eligibility, and claims are governed by the insurer's policy wording.

## Loyalty & Discounts

### Q: Can I earn or use loyalty points?
A: Entering airline/hotel loyalty numbers is supported on eligible bookings. Earning/redemption follows the supplier's rules.

### Q: Do you offer promo codes?
A: Occasionally, for select products and dates. Restrictions and blackout dates may apply.

## Privacy & Security

### Q: How is my data used?
A: Personal data is used to process your booking and provide support, in line with GDPR and our privacy policy. We share necessary details with suppliers only to fulfill your reservation.

## Support & Escalation

### Q: How do I get help or escalate an issue?
A: If your request is out of scope for the virtual assistant or you ask to escalate, your case is handed off to a human travel agent. For urgent issues within 48 hours of travel, contact support immediately.
