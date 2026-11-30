# Neues Ticket aus einem Satz, dann Liste und Ticket.

Output docs/videos/new-ticket.mp4
Output docs/videos/new-ticket.gif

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

Type "heddle new 'Kassenzettel im A5-Format drucken' --repo /demo/kasse --no-wake"
Enter
Sleep 1500ms

Type "heddle list"
Enter
Sleep 1500ms

Type "heddle show T-7"
Enter
Sleep 5500ms
