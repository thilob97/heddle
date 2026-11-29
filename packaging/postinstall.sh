#!/bin/sh
# Nach der Installation von deb/rpm: Hinweis auf den Wächter. Das Paket
# richtet keinen Benutzer-Dienst ein – postinst läuft als root und kennt die
# Sitzung der Benutzerin nicht. Der Hinweis erscheint nur bei der ersten
# Installation (deb: configure, rpm: 1), nicht bei jedem Update.
set -eu
case ${1:-} in
configure | 1)
	printf '\nheddle ist installiert: /usr/bin/heddle\n'
	printf 'Den Wächter als Benutzerin einrichten:  heddle tick --install\n'
	printf 'Daten liegen unter ~/.local/share/heddle (bzw. $HEDDLE_HOME).\n\n'
	;;
esac
exit 0
