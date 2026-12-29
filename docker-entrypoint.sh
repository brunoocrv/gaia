#!/bin/sh
# Volumes are mounted owned by root, so fix that before dropping to the bot user.
set -e
chown -R bot:bot /data
exec su-exec bot /usr/local/bin/bot
