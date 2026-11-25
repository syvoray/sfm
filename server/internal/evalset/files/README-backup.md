# backup-photos

Script that copies new photos from the phone folder to the NAS every night.

## Usage

    ./backup.sh --source ~/Phone/DCIM --dest /mnt/nas/photos

Requires rsync 3.2 or later. Schedule it with cron: `0 3 * * * /home/ana/bin/backup.sh`.
