# se

Checks and formats numbers a Swedish business meets, and knows the rates that change. Plain functions: no configuration, no network, nothing to wire.

```go
c, err := se.ParseCompanyNumber("5599990008") // c.String() == "559999-0008", c.VAT() == "SE559999000801"
v, err := se.ParseVATNumber("se 5599990008 01") // any EU country, or XI for Northern Ireland
p, err := se.ParsePersonalNumber("121212-1212", time.Now())
```

- **Passing means well-formed, not registered.** Look a company or VAT number up (Bolagsverket, VIES) when it matters.
- **Company numbers** (organisationsnummer) are checked by their check digit. The number doesn't tell the legal form: Skatteverket says so, and there is no function for it.
- **`VAT()`** is the number a company has *if* it is registered for VAT. Offer it as a suggestion.
- **Sole traders** use their personal number where companies have a company number.
- **Personal numbers** include coordination numbers (samordningsnummer, `Coordination()`). They are personal data: `String`, every `fmt` verb, `slog` and JSON show `19121212-****`, and errors never repeat the input. Only `Full()` gives the number.
- **VAT numbers** follow the structures published by the European Commission for its VIES service. Check digits are verified for Sweden only. Greece is `EL`.
- **Payments:** `ParseBankgiro` and `ParsePlusgiro` check numbers and write them the usual way. `Reference("1001", false)` makes a payment reference (OCR number), with a length digit when the bank agreement says so.
- **Rates come with dates:** `FoodVAT(day)` follows the lower VAT on food from 1 April 2026 to 31 December 2027. `LateInterest(amount, due, to, se.LateMargin)` follows the Interest Act, split where the Riksbank's reference rate changes. That rate is set twice a year and kept in this module: `ReferenceRate` says when it doesn't know a half-year yet and uses the latest it knows.

Every error wraps `ErrInvalid`.
