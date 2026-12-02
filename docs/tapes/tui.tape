# Terminal-Oberfläche: Posteingang, Board, Ticketdetail, Diff, Formulare.
# Die Screenshots gehen nach docs/screenshots; scripts/demo.sh legt vorher
# die Demo-Ablage aus scripts/demo/seed.sh an und baut bin/heddle.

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
Sleep 1500ms
Screenshot "/work/docs/screenshots/tui-inbox.png"
Sleep 300ms

Type "3"
Sleep 500ms
Type "l"
Sleep 200ms
Type "l"
Sleep 200ms
Type "l"
Sleep 800ms
Screenshot "/work/docs/screenshots/tui-board.png"
Sleep 300ms

Enter
Sleep 1500ms
Screenshot "/work/docs/screenshots/tui-detail.png"
Sleep 300ms

Type "G"
Sleep 800ms
Screenshot "/work/docs/screenshots/tui-history.png"
Sleep 300ms

Type "x"
Sleep 800ms
Type "j"
Sleep 300ms
Enter
Sleep 1200ms
Screenshot "/work/docs/screenshots/tui-diff.png"
Sleep 300ms
Escape
Sleep 300ms
Escape
Sleep 300ms
Escape
Sleep 800ms

Type "n"
Sleep 500ms
Type "Rabattstaffel im Kassenzettel konfigurierbar machen"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-new-ticket.png"
Sleep 300ms
Escape
Sleep 400ms

Type ":"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-palette.png"
Sleep 300ms
Escape
Sleep 400ms

Ctrl+A
Sleep 1200ms
Type "S"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-autopilot.png"
Sleep 300ms
Escape
Sleep 300ms
Escape
Sleep 500ms

Type "?"
Sleep 700ms
Screenshot "/work/docs/screenshots/tui-help.png"
Sleep 300ms
