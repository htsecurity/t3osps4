# shellcheck shell=bash
# tuning: memory and priority settings. Read by install.sh. All the work is in tune.sh, which can also be used alone.

tuning_about() { echo "memory and priority settings. They were measured on one console, and may gain nothing on yours"; }
tuning_files() { :; }   # tune.sh puts only the ones that this Linux understands, and keeps its own notes
tuning_packages() { :; }
tuning_notes() {
  echo "Up to these files, when this Linux understands them (UID is the number of $PS4_USER):"
  "$HERE/tuning/tune.sh" --list | sed 's/^/  /'
  echo "They count at once, and the compressed memory is emptied and started again with its new size."
  echo "What was there before is noted in /var/lib/ps4-tuning. One step alone: sudo tuning/tune.sh [--undo] writes|memory|priorities"
  echo "To compare before and after: sudo tuning/measure.sh before, sudo tuning/measure.sh after, tuning/measure.sh compare"
}
tuning_check() { :; }
tuning_before() { :; }
tuning_start() { run "$HERE/tuning/tune.sh" || stop "a setting could not be applied. The lines above say which one. It can be repeated."; }
tuning_stop() { run "$HERE/tuning/tune.sh" --undo || stop "a setting could not go back. The lines above say which one. It can be repeated."; }
tuning_after() { :; }
