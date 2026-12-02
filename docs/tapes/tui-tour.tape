# Rundgang durch die Terminal-Oberfläche: Posteingang, Ticket, Diff-Reiter,
# Kommentar und Befehlsprotokoll.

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
Sleep 3000ms

Enter
Sleep 1500ms

Type "]"
Sleep 700ms
Type "]"
Sleep 700ms
Type "]"
Sleep 2200ms
Type "j"
Sleep 700ms
Type "j"
Sleep 900ms

Type "c"
Sleep 1000ms
Type "Tausenderpunkt und Tests sehen gut aus."
Sleep 1200ms
Enter
Sleep 4000ms

Type "@"
Sleep 6000ms
