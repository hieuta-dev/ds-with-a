# Frontend spec

## Goal
A small, calm web page where a customer turns a long URL into a short one, plus a friendly page for links that do not exist.

## Owned paths
`web`, `cmd/mockapi`

## Contracts
- **Provides:** `web.Files` in [interfaces.md](contracts/interfaces.md), section 4.
- **Uses:** the HTTP API in [openapi.yaml](contracts/openapi.yaml). Only `POST /urls` is called from JavaScript.

## Requirements

### Files
Plain HTML, CSS and JavaScript, with no framework, build step or third-party download. The Content-Security-Policy blocks inline scripts, inline styles and `style` attributes, so all code lives in `web/static`.

### Create page (`index.html`)
- Fields: long URL (required) and custom alias (optional, with the hint "7 letters or numbers"). One "Shorten" button.
- Trim spaces around both values before sending. Leave out `customURL` when it is empty.
- Check the alias format as the user types and the long URL on submit. These checks help the user; the server's answer is final.
- While sending, disable the button and show progress, so a double click cannot create two links. Give up after 15 seconds with the network message below.
- On success, show `shortURL` exactly as returned, with "Copy" and "Open" buttons, and confirm the copy. If copying is blocked, select the text instead.
- On an error, keep what the user typed.
- With JavaScript off, show a short message that it is needed.

### Messages
Choose by `error.code`, never by `error.message`.

| Code | Where | Text |
|---|---|---|
| `invalid_long_url` | Long URL field | Enter a full web address starting with http:// or https://. Spaces and special characters must be percent-encoded, and links to this site can't be shortened. |
| `invalid_custom_url` | Alias field | Use exactly 7 letters or numbers. |
| `alias_taken` | Alias field | That alias is already taken. Try another. |
| `code_unavailable` | Above the button | We can't create links right now. Please try again in a moment. |
| `rate_limited` | Above the button | Too many links created. Please wait a few minutes and try again. |
| `invalid_request`, `internal_error`, anything unknown or not JSON | Above the button | Something went wrong. Please try again. |
| No reply or timeout | Above the button | We couldn't reach the server. Check your connection and try again. |

### Not-found page (`not-found.html`)
Says the link does not exist, suggests checking it (upper and lower case matter), and links to `/`. It works without JavaScript.

### Style
Inspired by Anthropic's look: warm, quiet and mostly text. Do not use Anthropic's name, logo or fonts.

| Colour | Light | Dark |
|---|---|---|
| Background | `#FAF9F5` | `#1F1E1D` |
| Text | `#141413` | `#FAF9F5` |
| Secondary text | `#5E5D59` | `#B0AEA5` |
| Button (clay) | `#D97757` | `#D97757` |
| Button text | `#141413` | `#141413` |
| Error text | `#A32D2D` | `#F0A0A0` |

- Serif heading (`Georgia, serif`) and system sans-serif for everything else.
- One centred column, at most 640px wide, with generous spacing. Follow the system's light or dark setting.
- Works from 320px wide without sideways scrolling; long URLs wrap.

### Accessibility
- Every field has a visible label, and its error is linked to it with `aria-describedby`.
- After an error, focus moves to the field concerned. Results and general errors are announced through a live region.
- Everything works by keyboard with a visible focus outline. Text contrast is at least 4.5:1. Respect reduced motion.

### Safety
Insert URLs with `textContent`, never `innerHTML`.

### Mock API (`cmd/mockapi`)
A small Go server, using only the standard library and `web.Files`, that follows `openapi.yaml`, including its headers. It keeps links in memory and does the basic format checks. These aliases force a result:

| Alias | Result |
|---|---|
| `taken00` | 409 `alias_taken` |
| `limit00` | 429 `rate_limited` |
| `down000` | 503 `code_unavailable` |
| `error00` | 500 `internal_error` |
| `slow000` | 201 after 3 seconds |

It is for development only and is never deployed.

## Working alone
`make mock` serves the pages and API at `http://localhost:8080`. No database or backend is needed.

## Tests
- Go tests: `web.Files` contains the three entries in the contract; pages have no inline scripts or styles; each mock alias gives its documented result.
- In a real browser against the mock: success, copy, open, every row in the message table, double click, keyboard only, 320px wide, light and dark.

## Definition of done
- All tests above pass, with no errors in the browser console.
- The mock API matches every `POST /urls` and `/r` response in `openapi.yaml`, except the 503 on `/r`.

## Out of scope
Link lists or history, login, analytics, QR codes, translations.
