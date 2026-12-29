# shellcheck shell=sh
# The TV (tty1) opens the menu; PS4_MENU is set for the terminal opened from the menu itself.
if [ "$(tty)" = /dev/tty1 ] && [ -z "$PS4_MENU" ]; then /usr/local/bin/ps4-menu; fi
