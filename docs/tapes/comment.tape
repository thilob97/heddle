# Kommentar mit @mensch, danach der Verlauf des Tickets.

Output docs/videos/comment.mp4
Output docs/videos/comment.gif

Set Shell "bash"
Set FontSize 16
Set Width 1150
Set Height 760
Set Theme "Dracula"
Set TypingSpeed 25ms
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

Type "heddle comment T-1 --from zap '@mensch Bitte die Schriftgröße bestätigen, dann liefere ich das PDF.'"
Enter
Sleep 1500ms

Type "heddle events T-1 --limit 8"
Enter
Sleep 2000ms

Type "heddle show T-1"
Enter
Sleep 4500ms
