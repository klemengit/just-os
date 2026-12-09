#
# /etc/bash.bashrc (just-os): Arch's file without the eager bash-completion load
# (about 35 ms per shell) and without its window-title code. just-os's bash/rc
# loads completion on the first Tab and sets the title itself.
#

# If not running interactively, don't do anything
[[ $- != *i* ]] && return

# Prevent doublesourcing
if [[ -z "${BASHRCSOURCED}" ]] ; then
  BASHRCSOURCED="Y"
  # the check is bash's default value
  [[ "$PS1" = '\s-\v\$ ' ]] && PS1='[\u@\h \W]\$ '
fi
