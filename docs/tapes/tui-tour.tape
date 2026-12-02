# Rundgang durch die Terminal-Oberfläche: Board, Ticket in Prüfung,
# Änderungen und Diff ansehen, kommentieren, zurück zum Board.

Output docs/videos/tui.mp4
Output docs/videos/tui.gif

Set Shell "bash"
Set FontSize 16
Set Width 1150
Set Height 760
Set Theme "Dracula"
Set TypingSpeed 20ms
Set Framerate 15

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
Sleep 2000ms

Type "3"
Sleep 1200ms
Type "l"
Sleep 250ms
Type "l"
Sleep 250ms
Type "l"
Sleep 800ms

Enter
Sleep 2000ms

Type "G"
Sleep 1200ms

Type "x"
Sleep 1200ms
Type "j"
Sleep 400ms
Enter
Sleep 2500ms
Type "j"
Sleep 250ms
Type "j"
Sleep 250ms
Type "j"
Sleep 250ms
Type "j"
Sleep 1200ms

Escape
Sleep 600ms
Escape
Sleep 600ms

Type "c"
Sleep 1200ms
Type "Tausenderpunkt und Tests sehen gut aus."
Sleep 500ms
Enter
Sleep 3000ms

Escape
Sleep 1500ms
