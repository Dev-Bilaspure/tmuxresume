Output demo.gif
Output demo.mp4

Set Shell zsh
Set FontSize 18
Set Width 1280
Set Height 720
Set Padding 24
Set Theme "Catppuccin Mocha"
Set TypingSpeed 45ms

Hide
Type "source ~/.zshrc && cd ~/projects/api && clear" Enter
Type "tmux new -d -s demo -n agent && tmux send -t demo:agent 'claude' Enter" Enter
Type "tmux new-window -d -t demo -n code -c ~/projects/api && tmux split-window -d -h -t demo:code -c ~/projects/web" Enter
Type "tmux new-window -d -t demo -n server -c ~/projects/web 'python3 -m http.server 8080'" Enter
Type "tmux attach -t demo:agent" Enter
Sleep 1.5s
Show

Sleep 1s
Type "How do I undo my last commit but keep the changes?"
Sleep 300ms
Enter
Sleep 2.5s

Ctrl+B
Type "d"
Sleep 800ms
Type "clear" Enter
Type "tmuxresume ls" Enter
Sleep 2.5s
Type "tmuxresume show demo" Enter
Sleep 3.5s

Type "# simulate a restart: the tmux server and everything in it goes away" Enter
Sleep 600ms
Type "tmux kill-server" Enter
Sleep 600ms
Type "tmux ls" Enter
Sleep 2s

Type "clear" Enter
Type "tmuxresume resume demo" Enter
Sleep 3.5s

Ctrl+B
Type "2"
Sleep 2s
Ctrl+B
Type "3"
Sleep 2.5s
Ctrl+B
Type "1"
Sleep 2.5s
