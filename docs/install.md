# Install Garage manager on OpenMediaVault

You need a 64-bit x86 (AMD64) NAS and a folder on its own disk. Use a local disk for the data folder. A mounted SMB or NFS share can break the file locking the app needs.

The OpenMediaVault screens below come from the OMV-Extras documentation for OpenMediaVault 8, because a test can't click through them. Check the version on your NAS and use the plugin guide for that version if it differs. Every terminal command in this guide was run as written in a Debian 13 test container with its own Docker, using an AMD64 image and test records. Only the example paths and names were filled in. That covers the data folder command, the update, stopping the app, listing and restoring a safe copy, putting the old database back, and resetting the password. The same test opened the setup page and Settings, used **Back up now** and **Download backup**, and found the `backups` and `parts-receipts` folders that the backup section names. The image came from a test registry because no version is published yet, so the test's environment file had one more line naming that registry. The Tailscale steps come from Tailscale's documentation. Nobody has run these steps on OpenMediaVault itself, checked its screens, tried a NAS backup tool or tested the Tailscale connection on a NAS yet. [Docker in OpenMediaVault 8](https://wiki.omv-extras.org/doku.php?id=omv8:docker_in_omv), [Compose plugin for OpenMediaVault 8](https://wiki.omv-extras.org/doku.php?id=omv8:omv8_plugins:docker_compose), [Compose plugin for OpenMediaVault 7](https://wiki.omv-extras.org/doku.php?id=omv7:omv7_plugins:docker_compose).

## Install

1. Install OMV-Extras, Docker and the Compose plugin using the guide for your version. In **Services > Compose > Settings**, choose a shared folder for **Compose Files**. This folder holds the app's configuration. Keep the app's data in a separate folder on a local disk. [Docker in OpenMediaVault 8](https://wiki.omv-extras.org/doku.php?id=omv8:docker_in_omv), [Docker in OpenMediaVault 7](https://wiki.omv-extras.org/doku.php?id=omv7:docker_in_omv).
2. In **Storage > Shared Folders**, add a folder named `garage-data` and select a local disk. Copy the folder's **Absolute Path**. Use the NAS's keyboard and screen to sign in as `root`, or use your existing private SSH connection as `root`. Run this command with the path you copied. It gives the app's user, number 10001, permission to write there. [OpenMediaVault shared folders](https://docs.openmediavault.org/en/stable/administration/storage/sharedfolders.html).

   ```sh
   install -d -m 0700 -o 10001 -g 10001 "/path/on/nas/garage-data"
   ```

3. In **Services > Compose > Files**, open the **Add** menu. Choose **Add** on version 8 or **Create** on version 7 and name it `garage`. Paste the contents of [compose.yaml](../compose.yaml) into **File**. In **Environment**, enter the same full path you used above and your time zone. The app uses this time zone for dates and its 3 a.m. safe copy.

   ```dotenv
   GARAGE_DATA_DIR="/path/on/nas/garage-data"
   TZ=America/New_York
   ```

4. Save, select `garage`, choose **Check**, then **Up**. Docker downloads and starts the app.
5. From a computer on your home network, open `http://NAS-ADDRESS:8080`, replacing `NAS-ADDRESS` with the NAS's local IPv4 address. The setup page asks for a password and the name to use on printouts. Choose a password of at least eight characters.

The image becomes available after the maintainer publishes the first version and makes the GitHub Container Registry package public. [GitHub Container Registry documentation](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry).

## Reach the app over Tailscale

Install Tailscale on the NAS and on the computer, and sign both in to the same Tailscale account. Tailscale's install page has the steps for each system, and the NAS uses the Linux steps. When you're signed in to the NAS as `root`, leave `sudo` out of Tailscale's commands. [Install Tailscale](https://tailscale.com/docs/install), [Install Tailscale on Linux](https://tailscale.com/docs/install/linux).

Find the NAS in the Tailscale device list and copy its `100.x.y.z` address. On the computer, open `http://100.x.y.z:8080` with that address. Keep the NAS behind your router's firewall and leave port forwarding off for port 8080. [Tailscale IP addresses](https://tailscale.com/docs/concepts/tailscale-ip-addresses).

## Update

In **Services > Compose > Files**, select `garage`, choose **Pull**, then **Up**. **Up** replaces the running container with one made from the new image. Open **Settings** in the app to see the version. If the new version needs to upgrade your records, the app makes a safe copy first.

For the terminal steps below, sign in as `root` on the NAS as you did during installation. In **Storage > Shared Folders**, copy the **Absolute Path** of the folder you chose for **Compose Files**. Replace `/path/to/compose-files` in the first command with that path. The `garage` subfolder holds `garage.yml` and `garage.env`. The next two commands do the same work as **Pull** and **Up**.

```sh
cd "/path/to/compose-files/garage"
docker compose --env-file garage.env -f garage.yml pull
docker compose --env-file garage.env -f garage.yml up -d
```

## Restore a safe copy

A safe copy brings the records back to the time the copy was made. It also brings back the password from that time. Save a **Download backup** zip from **Settings** first if the app still opens.

1. From the Compose folder, stop the app.

   ```sh
   docker compose --env-file garage.env -f garage.yml stop
   ```

2. Go to the data folder in the shell and list the safe copies.

   ```sh
   cd "/path/on/nas/garage-data"
   ls -1 backups
   ```

3. Replace the example filename with the safe copy you want. Paste this block as one command. It saves the current database and its companion files in a new `before-restore.*` folder before replacing the database.

   ```sh
   (
     set -e
     copy="20261209T080000.000000000Z-000001.db"
     saved=$(mktemp -d before-restore.XXXXXX)
     install -m 0600 -o 10001 -g 10001 "backups/$copy" "$saved/restored.db"
     for file in garage.db garage.db-wal garage.db-shm; do
       if [ -f "$file" ]; then
         cp -p -- "$file" "$saved/"
       fi
     done
     printf 'Saved the old database in %s\n' "$saved"
     rm -f -- garage.db-wal garage.db-shm
     mv -- "$saved/restored.db" garage.db
     printf 'Restore complete.\n'
   )
   ```

   Wait for **Restore complete.** If the command stops early, keep the app stopped. If it printed **Saved the old database**, you can put the old database back. Replace the example folder name with the one it printed and run this block from the same data folder.

   ```sh
   (
     set -e
     saved="before-restore.XXXXXX"
     test -s "$saved/garage.db"
     cp -p -- "$saved/garage.db" garage.db
     for file in garage.db-wal garage.db-shm; do
       if [ -f "$saved/$file" ]; then
         cp -p -- "$saved/$file" "$file"
       else
         rm -f -- "$file"
       fi
     done
     printf 'Rollback complete.\n'
   )
   ```

   A safe copy restores the records. It cannot bring back a parts receipt file that was deleted. To recover missing files, use the matching `parts-receipts` folder from your NAS backup or the download zip. The zip names its database copy `garage.db`. The app's user, number 10001, needs to own the restored files.

4. Return to the Compose folder and run the **Up** command from the update section. Open the app and check that your records are back.

## Reset the password

From the Compose folder, run this while the app is up.

```sh
docker compose --env-file garage.env -f garage.yml exec garage garage reset-password -data /data
```

The command signs out every browser. Open the app and choose a new password on the setup page. The name on printouts and the records are still there.

## Include the app in your NAS backup

From the data folder, include `backups` and `parts-receipts`. Exclude the live `garage.db` and its `-wal` and `-shm` files. If your backup lets you choose folders, select just those two. Keep the Compose file and its environment file so you can set the app up again.

For a separate copy you can take off the NAS, choose **Download backup** in **Settings**. That zip pairs a fresh safe copy with the parts receipt files that go with it.
