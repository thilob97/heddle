# Terminal-Oberfläche im LazyGit-Stil: Übersicht, Reiter, Board, Popups,
# Befehlsprotokoll und Autopilot. scripts/demo.sh legt vorher die Demo-Ablage
# aus scripts/demo/seed.sh an und baut bin/heddle.

Set Shell "bash"
Set FontSize 16
Set Width 1150
Set Height 760
Set Theme "Dracula"
Set TypingSpeed 20ms

Hide
Type "export HEDDLE_HOME=/demo/home HEDDLE_TICK_AUTOSTART=0"
Enter
Type "export PATH=/demo/bin:$PATH PS1='heddle $ '"
Enter
Type "cd /demo/kasse"
Enter
Type "clear"
Enter
Sleep 500ms
Show

Type "heddle tui"
Enter
Sleep 2500ms
Screenshot "/work/docs/screenshots/tui-inbox.png"
Sleep 300ms

Enter
Sleep 1200ms
Screenshot "/work/docs/screenshots/tui-detail.png"
Sleep 300ms

Type "]"
Sleep 900ms
Screenshot "/work/docs/screenshots/tui-history.png"
Sleep 300ms

Type "]"
Sleep 600ms
Type "]"
Sleep 1800ms
Screenshot "/work/docs/screenshots/tui-diff.png"
Sleep 300ms

Type "b"
Sleep 1500ms
Screenshot "/work/docs/screenshots/tui-board.png"
Sleep 300ms
Type "b"
Sleep 500ms

Type "?"
Sleep 900ms
Screenshot "/work/docs/screenshots/tui-help.png"
Sleep 300ms
Escape
Sleep 400ms

Type ":"
Sleep 300ms
Type "heddle list"
Sleep 400ms
Enter
Sleep 300ms
Enter
Sleep 1500ms
Escape
Sleep 400ms
Type "@"
Sleep 800ms
Screenshot "/work/docs/screenshots/tui-command-log.png"
Sleep 300ms
Type "@"
Sleep 400ms

Type "n"
Sleep 500ms
Type "Rabattstaffel im Kassenzettel konfigurierbar machen"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-new-ticket.png"
Sleep 300ms
Escape
Sleep 400ms

Type ":"
Sleep 400ms
Type "heddle"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-palette.png"
Sleep 300ms
Escape
Sleep 400ms

Ctrl+A
Sleep 1500ms
Type "S"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-autopilot.png"
Sleep 300ms
Escape
Sleep 300ms
Escape
Sleep 500ms
