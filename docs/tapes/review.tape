# Prüffall: Diff, Prüflauf und Abnahme.

Output docs/videos/review.mp4
Output docs/videos/review.gif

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

Type "heddle diff T-3"
Enter
Sleep 2000ms

Type "heddle verify T-3 --from ada"
Enter
Sleep 2500ms

Type "heddle accept T-3"
Enter
Sleep 2500ms

Type "heddle list"
Enter
Sleep 3000ms
