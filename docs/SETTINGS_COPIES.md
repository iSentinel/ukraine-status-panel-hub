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

1. On the page of the Hub open **Settings copies** and click the date. The
   browser saves a file.
2. On the page of the panel open **Settings backup**, choose the file and press
   **Import & reboot**.

The Hub itself never writes settings to a panel.

**The file has no passwords and no keys:** the panel leaves them out. On the
same panel the stored ones stay. After a factory reset or on another panel type
them again: Wi-Fi, page password, SvitloBot, MQTT, alert server.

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
