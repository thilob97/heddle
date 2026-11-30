# Screenshots für die README: 100×30 Zeichen, dunkles Dracula-Theme.
# Wird von scripts/demo.sh mit /work und /demo gemountet.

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

Type "heddle list"
Enter
Sleep 1s
Screenshot "/work/docs/screenshots/list.png"
Sleep 500ms

Type "clear"
Enter
Type "heddle show T-3 | head -n 28"
Enter
Sleep 1s
Screenshot "/work/docs/screenshots/show.png"
Sleep 500ms

Type "clear"
Enter
Type "heddle inbox"
Enter
Sleep 1s
Screenshot "/work/docs/screenshots/inbox.png"
Sleep 500ms

Type "clear"
Enter
Type "heddle report"
Enter
Sleep 1s
Screenshot "/work/docs/screenshots/report.png"
Sleep 500ms

Type "clear"
Enter
Type "heddle --help | head -n 27"
Enter
Sleep 1s
Screenshot "/work/docs/screenshots/help.png"
Sleep 500ms
