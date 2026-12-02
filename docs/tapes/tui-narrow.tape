# Schmaler Ausschnitt der Terminal-Oberfläche: 80 Spalten, 24 Zeilen.

Set Shell "bash"
Set FontSize 16
Set Width 920
Set Height 664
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
Screenshot "/work/docs/screenshots/tui-narrow.png"
Sleep 300ms
