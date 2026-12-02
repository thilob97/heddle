# Terminal-Oberfläche: Posteingang, Ticketliste, Board und Detail.
# Die Screenshots gehen nach /shots; dem VHS-Container wird dafür
# /tmp/tui-shots als /shots gemountet.
# Voraussetzung: Demo-Ablage aus scripts/demo.sh seed und bin/heddle unter
# /demo/bin.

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
Sleep 1200ms
Screenshot "/shots/tui-inbox.png"
Sleep 300ms

Type "2"
Sleep 700ms
Screenshot "/shots/tui-tickets.png"
Sleep 300ms

Type "3"
Sleep 700ms
Screenshot "/shots/tui-board.png"
Sleep 300ms

Type "2"
Sleep 400ms
Type "j"
Sleep 300ms
Enter
Sleep 900ms
Screenshot "/shots/tui-detail.png"
Sleep 300ms
