sh -c 'd="$HOME/.local/bin"; n="$d/sulky.new"
mkdir -p "$d" || exit 1
umask 077
cat > "$n" && chmod 755 "$n" && "$n" --version >/dev/null && mv -f "$n" "$d/sulky" || { s=$?; rm -f "$n"; exit "$s"; }'
