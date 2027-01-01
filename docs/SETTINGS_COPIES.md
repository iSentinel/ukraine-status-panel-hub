# Copies of the settings of your panels

USP Hub can keep the settings of every panel in files. They help after a
wrong change, a factory reset or when a panel is replaced.

## Switch it on

1. Add one line to `panels.json`:

   ```json
   {
     "panels": [
       {"name": "Kitchen", "host": "192.168.1.50"}
     ],
     "settingsCopies": true
   }
   ```

2. The Hub needs a folder for its data, the option `-data`. The service for
   Debian and `compose.yaml` of this repository have it already.
3. Set the password of the page, `USP_HUB_PASSWORD`: a copy holds the names of
   your Wi-Fi networks and your weather place. Without a password the Hub does
   not start with this line.
4. Start the Hub again. The first copies are there after a minute.

## Put settings back

On the page of the Hub open **Settings copies** and press **Put back** next to
the date. The Hub first saves the settings that the panel has now, so you can go
back. Then it sends the copy, and the panel starts again.

- The name of the panel, its Wi-Fi networks and its page password stay as they
  are, so the panel stays in reach.
- During an air alert the Hub sends nothing: try again after it.
- When the panel does not confirm the settings, the page says so. They may have
  arrived all the same: wait a minute and look at the page of the panel. The Hub
  never sends them again by itself.
- In a group ([GROUPS.md](GROUPS.md)) restore the main panel. The others take
  its settings again anyway.

The Hub never puts a copy back by itself. A click on the date saves the copy as
a file; the page of the panel can read it under **Settings backup**.

**A copy has no passwords and no keys:** the panel leaves them out. On the same
panel the stored ones stay. After a factory reset or on another panel type them
again: page password, SvitloBot, MQTT, alert server.

## Replace a panel

1. Connect the new panel to your Wi-Fi. Do not set a page password yet, unless
   it is the one that the Hub knows.
2. In **Settings copies** press **Replace with a new panel** on the card of the
   old one, and choose the new panel. The Hub asks every device of the home
   network once to find it.
3. The new panel gets the newest copy and starts again. It takes the place of
   the old one in the Hub: the name, the groups, the calendars, the values, the
   history.
4. Type the passwords and keys on the page of the new panel.

An address that belongs to a panel of the Hub already is refused.

The new panel keeps its own colours of the glass, because they depend on the
device. This needs the setup on the page ([SETUP.md](SETUP.md)). When the search
does not find the panel, enter its address in **Setup** in place of the old one
and press **Put back** after that.

## Good to know

- The Hub reads the settings once a day and after its own start. It saves a copy
  only when something has changed, and keeps the newest 30 for a panel.
- **Alerts come first.** During an alert, or while the panel does not know
  whether there is one, the copy waits.
- After a failure the Hub tries again an hour later. The page says why there is
  no copy.
- The Hub checks every answer. It saves only the whole settings of USP Mini
  0.5.4 or newer, and nothing when it finds a password or a key inside.
- The files are in the folder `settings` inside the data folder, with one folder
  for each panel. A panel with a new name in `panels.json` gets a new folder;
  the old one stays until you delete it.
