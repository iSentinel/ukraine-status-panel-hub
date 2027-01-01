# Messages to the phone

The Hub writes to Telegram or [ntfy](https://ntfy.sh) when something happens at
home that you want to know when you are away.

| Name in the file | What it is about |
|---|---|
| `offline` | the Hub has had no status of a panel for two requests in a row, about two minutes, and when it is there again. The message says why: no answer, the web password, short of memory, a refusal or an answer that makes no sense |
| `restart` | a panel started again because of a fault: a program error, it was stuck, its supply voltage dropped, the router stopped answering it. A restart that you asked for is not reported |
| `urgent` | a UPS went to battery, and back to mains ([VALUES.md](VALUES.md)) |
| `mains` | the power went off or came back. Only for panels that watch the mains themselves, with SvitloBot turned on. When several watch, all of them must say the same |
| `plan` | the outage schedule of a panel has an outage within 30 minutes. A schedule that could not be read again for an hour says nothing. This needs a firmware newer than 0.6.2 |

**The Hub does not write about air alerts.** It asks the panels once a minute
and a message can come late. Follow the official signals.

## Telegram

1. Open [@BotFather](https://t.me/BotFather) in Telegram, send `/newbot` and
   copy the token.
2. Write anything to your new bot: a bot may not write first. For a group, add
   the bot to the group and write there.
3. On the page of the Hub open **Setup**, **Messages to the phone**, **Add
   Telegram**. Enter the token and press **Find my chat**.
   When several chats have written to the bot, choose one.
4. Press **Save**, then **Send a test**.

## ntfy

1. Install the ntfy app and subscribe to a topic with a long name that is hard
   to guess. Whoever knows the name can read the messages.
2. **Setup**, **Messages to the phone**, **Add ntfy**: enter the whole address,
   for example `https://ntfy.sh/my-home-x7Kq2mP9`. An own server at home may
   have an address such as `http://192.168.1.5:8093/home`.
3. Press **Save**, then **Send a test**.

## Without the page

In `panels.json`:

```json
"notify": {
  "telegramChat": "123456789",
  "ntfy": true,
  "about": ["offline", "restart", "urgent", "mains", "plan"]
}
```

Leave out what you do not need; without `about` the Hub writes about
everything. The token and the topic are secrets and stand in the environment:

```
USP_HUB_TELEGRAM_TOKEN=123456:ABC-DEF
USP_HUB_NTFY=https://ntfy.sh/my-home-x7Kq2mP9
```

## Good to know

- News of 20 seconds go into one message. Every line begins with the time when
  it happened.
- Without internet the Hub tries again for about 50 minutes, then it gives the
  message up. When the power is off, the router and the Hub need a UPS for a
  message to leave the house.
- At most 20 messages in an hour go to each of the two.
- A message holds names of panels and sources, and what happened. It goes
  through the servers of Telegram or ntfy, so nothing is sent before you set it
  up.
- The Hub begins anew after every change of the setup. A panel that is still
  lost is then reported once more.
