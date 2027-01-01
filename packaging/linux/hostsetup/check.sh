sh -c 'b="$HOME/.local/bin/sulky"
echo "uname=$(uname -sm)"
echo "user=$(id -un)"
echo "home=$HOME"
echo "path=$(command -v sulky)"
if [ -x "$b" ]; then echo "bin=$("$b" --version 2>/dev/null | head -n 1)"; else echo "bin="; fi
echo "linger=$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)"
case ":$PATH:" in *":$HOME/.local/bin:"*) echo "onpath=yes";; *) echo "onpath=no";; esac'
