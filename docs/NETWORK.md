# Network health

The part **Network health** of the page shows how every panel is connected, what
went wrong in the last day, week or month, and the likely cause.

The Hub asks the panels nothing in addition. It reads the answers that it gets
once a minute anyway. Most losses of Wi-Fi are shorter than that, but a panel
remembers them and tells them later, so they are in the list too.

## What is in the list

| Line | Who noticed it |
|---|---|
| had no Wi-Fi | The panel. ESP32 boards tell their last four losses, the SmallTV Ultra those in its journal of 31 lines. When there were more between two answers, the Hub knows only how many |
| got no answer to alert checks | The panel: Wi-Fi was there, but no answer came for some time |
| had no memory for an alert check | The panel. Troubles within five minutes are one line |
| did not answer the Hub | The Hub, after two requests in a row. The time counts from the first one, so it can be wrong by a minute |
| started again | The Hub, from the uptime |

An Ultra notes the time of its Wi-Fi events only for the first 18 hours after a
start. Later losses are counted without their time.

## The likely cause

The cause is a guess, and the facts stand above it. Several panels at the same
time point to the router, the home network, the power or the computer of the Hub.
For one panel the Hub looks for a restart and a loss of Wi-Fi at the same time,
then at the code that Wi-Fi gave, then at the signal (weaker than -80 dBm). When
nothing fits there is no cause.

## Where it is kept

In the files of the history in the data folder, the option `-data`, for 30
days, and at most the last 2000 lines of all panels. Without a data folder the list
ends with the Hub. There are no names of networks, addresses or passwords in it.

A program can read the list too:

```bash
curl -u me:PASSWORD "http://HUB:8080/api/network?days=7"
```
