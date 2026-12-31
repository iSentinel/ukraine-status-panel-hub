# Collector of diagnostic reports

[Русский](README_RU.md)

Receives the reports of the diagnostic firmware of USP Mini and shows them to
the developer. It runs on Cloudflare Workers, apart from the Hub at home. The
usual firmware and the Hub send nothing here.

The diagnostic firmware does not exist yet. Until then `tools/fake_panel.mjs`
stands in for a panel.

## What it stores

Only the fields described in [src/report.js](src/report.js). A report with one
unknown field, or with a value of another shape, is refused as a whole. The
format has no place for a Wi-Fi name, an address, a town or a password.

- Reports: 30 days. Totals of each day (Kyiv time): one year.
- The collector does not store the internet address of the sender, and its
  request logs are off. Cloudflare itself sees the address, as any server does.
- A panel can delete all of its data, and so can the developer on the page.

## Start it

You need Node.js 22 or newer and a free Cloudflare account.

```
cd collector
npm ci
npx wrangler login
npm run deploy
npx wrangler secret put ADMIN_PASSWORD
```

`npm run deploy` creates the database, starts the collector and prints its
address, `https://usp-collector.<your name>.workers.dev`. Wrangler writes the
number of the database into `wrangler.jsonc`; keep that line on your computer.
The page asks for the password (at least 16 characters); the user name can be
anything. Without the secret the page stays closed, and reports are accepted.

Messages about crashes and silent panels in Telegram are optional. Make a bot
with @BotFather, write to it once, then:

```
npx wrangler secret put TELEGRAM_TOKEN
npx wrangler secret put TELEGRAM_CHAT
```

The chat number is in `message.chat.id` of
`https://api.telegram.org/bot<token>/getUpdates`.

Check it with a made-up panel, then delete that panel on the page:

```
node tools/fake_panel.mjs https://usp-collector.<your name>.workers.dev 1
```

## Requests of a panel

The header `Authorization: Bearer <32 hexadecimal digits>` holds the key that
the panel made for itself. The first report ties it to the number of the panel;
only its SHA-256 is stored. Answers have no body, so nobody can command a panel
through the collector.

| Request | Body |
|---|---|
| `POST /v1/report` | a report, up to 1536 bytes |
| `POST /v1/forget` | the number of the panel: delete all of its data |

| Answer | Meaning |
|---|---|
| 204 | done |
| 400, 413 | not in the format, too long |
| 401, 403 | no key, or the key of another panel |
| 429 | less than a minute after the last report |
| 503 | too many panels: 200 in all, 50 new ones a day |

A report is known by the number of the panel, `boot` (higher at every start) and
`n` (its number since the start), and never changes. The counters cover the time
since the report before it. Until a report gets 204, the panel sends the same
report again, not newer counters under the same number: the collector ignores a
report that it already has, keeps the time when the first one came, and answers
204. So nothing is counted twice, also around midnight. A late report is stored,
but the page goes on showing the newest one.

- A repeat is known for 30 days, as long as the reports are kept. A panel
  therefore drops a report that it could not send for 20 days.
- `mem.low`, `wifi.longest` (seconds) and `alerts.late` (milliseconds) are the
  lowest and highest values since the start of the panel, not since the last report.
- Deleting the data does not stop a panel. If it goes on sending under the same
  number, it is added again as a new one.
- The page shows the time of the newest report. The message about a silent panel
  goes by its last contact, which is any request that was accepted, a repeat too.

## Limits

- Anyone can send made-up reports under a new number. The limits above keep
  the database from filling up, but the data is not proof.
- The free plan allows 100,000 requests a day. A panel sends about 96.

## Test

`npm test` runs the collector in the local copy of Cloudflare Workers with a
real database and opens the page in Chromium (`npx playwright install chromium`
once, or the path of a browser in `CHROMIUM`).
