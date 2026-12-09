# Install Garage manager on OpenMediaVault

You need a 64-bit x86 (AMD64) NAS and a folder on its own disk. Use a local disk for the data folder. A mounted SMB or NFS share can break the file locking the app needs.

The OpenMediaVault screens below come from the OMV-Extras documentation for OpenMediaVault 8. Check the version on your NAS and use the plugin guide for that version if it differs. The Docker Compose commands were run on a local Docker installation with an AMD64 image and test records. The OpenMediaVault screens and Tailscale connection still need to be checked on the NAS. [Docker in OpenMediaVault 8](https://wiki.omv-extras.org/doku.php?id=omv8:docker_in_omv), [Compose plugin for OpenMediaVault 8](https://wiki.omv-extras.org/doku.php?id=omv8:omv8_plugins:docker_compose), [Compose plugin for OpenMediaVault 7](https://wiki.omv-extras.org/doku.php?id=omv7:omv7_plugins:docker_compose).

## Install

1. Follow **Docker in OpenMediaVault 8** above to install OMV-Extras, Docker and the Compose plugin. In **Services > Compose > Settings**, choose a shared folder for **Compose Files**. This folder holds the app's configuration. Keep the app's data in a separate folder on a local disk.
2. Open an administrator shell on the NAS. In this command, replace `/path/on/nas/garage-data` with the full path to a new folder on the local disk. The command gives the app's user, number 10001, permission to write there.

   ```sh
   install -d -m 0700 -o 10001 -g 10001 "/path/on/nas/garage-data"
   ```

3. In **Services > Compose > Files**, choose **Add > Add** and name it `garage`. Paste the contents of [compose.yaml](../compose.yaml) into **File**. In **Environment**, enter the same full path you used above and your time zone. The app uses this time zone for dates and its 3 a.m. safe copy.

   ```dotenv
   GARAGE_DATA_DIR="/path/on/nas/garage-data"
   TZ=America/New_York
   ```

4. Save, select `garage`, choose **Check**, then **Up**. Docker downloads and starts the app.
5. From a computer on your home network, open `http://NAS-ADDRESS:8080`, replacing `NAS-ADDRESS` with the NAS's local IP address. The setup page asks for a password and the name to use on printouts. Choose a password of at least eight characters.

The image becomes available after the maintainer publishes the first version and makes the GitHub Container Registry package public. [GitHub Container Registry documentation](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry).

## Reach the app over Tailscale

Connect the NAS and the computer to the same Tailscale network. Find the NAS in the Tailscale device list and copy its `100.x.y.z` address. On the computer, open `http://100.x.y.z:8080` with that address. Keep the app on your home network and Tailscale. Leave router port forwarding off for port 8080. [Tailscale IP addresses](https://tailscale.com/docs/concepts/tailscale-ip-addresses).

## Update

In **Services > Compose > Files**, select `garage`, choose **Pull**, then **Up**. **Up** replaces the running container with one made from the new image. Open **Settings** in the app to see the version. If the new version needs to upgrade your records, the app makes a safe copy first.

For the terminal steps below, use an administrator shell on the NAS. Run the Compose commands from the `garage` subfolder of the **Compose Files** folder. OpenMediaVault stores `garage.yml` and `garage.env` there. The terminal equivalent of **Pull** and **Up** is:

```sh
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
   copy="20261209T080000.000000000Z-000001.db"
   saved=$(mktemp -d before-restore.XXXXXX) &&
     install -m 0600 -o 10001 -g 10001 "backups/$copy" "$saved/restored.db" &&
     for file in garage.db garage.db-wal garage.db-shm; do
       if [ -f "$file" ]; then
         cp -p -- "$file" "$saved/" || exit 1
       fi
     done &&
     rm -f -- garage.db-wal garage.db-shm &&
     mv -- "$saved/restored.db" garage.db
   ```

   If the command reports an error, keep the app stopped until you have checked that `garage.db` is in place. Leave `parts-receipts` in place when restoring a safe copy on the same NAS. If the data disk failed, restore the safe copy and its matching `parts-receipts` folder from your NAS backup or the download zip. The zip names its database copy `garage.db`. The app's user, number 10001, needs to own the restored files.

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
