"""Run the installed shell logic with isolated tracker, routes and stock writes."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
HELPER = ROOT / 'openwrt/libexec/reconnect'
HOOK = ROOT / 'openwrt/hotplug.d/iface/19-mwan3-autobalancer'

STOCK = r"""
MWAN3TRACK_STATUS_DIR=.
uci() {
    case "$3" in
        *.enabled) echo 1 ;;
        *.mode) echo "$MODE" ;;
        *.policy) echo custom ;;
    esac
}
ubus() { test "$RUNNING" = 1 && echo true; }
jsonfilter() { cat; }
config_load() { :; }
config_get() {
    case "$2.$3" in
        custom.TYPE) value=policy ;;
        custom.use_member) value="first second" ;;
        first.TYPE|second.TYPE) value=member ;;
        first.interface) value=cable ;;
        second.interface) value=cell ;;
        *.track_ip) value="$TARGET" ;;
        *.family) value="$FAMILY" ;;
        *.enabled) value=1 ;;
        *) value= ;;
    esac
    export "$1=$value"
}
mwan3_get_iface_hotplug_state() { cat state; }
mwan3_get_iface_id() { export "$1=$TABLE"; }
mwan3_init() { test "$RACE" = 0 || echo offline > "$iface/STATUS"; }
network_is_up() { test "$UP" = 1; }
network_get_device() { export "$1=$LIVE"; }
network_get_ipaddr() { export "$1=192.0.2.1"; }
ip() { test "$5" = "$TABLE" && echo "default dev $ROUTE"; }
flock() { test "$LOCK" = 1; }
sleep() { if test "$LATE" = 1; then echo 101 > "$iface/TIME"; fi; }
logger() { :; }
mwan3_set_iface_hotplug_state() { echo "$1 $2" >> calls; }
mwan3_create_policies_iptables() { echo "$1" >> calls; }
"""


class Reconnect(unittest.TestCase):
    def check_case(self, expected='', iface='cell', **overrides):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            env = dict(os.environ, MODE='automatic', TARGET='dns.test', FAMILY='ipv4', LIVE='wwan5',
                       ROUTE='wwan5', TABLE='7', UP='1', RUNNING='1', LOCK='1',
                       RACE='0', LATE='0', STATUS='online', TIME='101', LOST='0',
                       POLICY='offline')
            env.update(overrides)
            (root / iface).mkdir()
            (root / 'state').write_text(env['POLICY'] + '\n')
            (root / iface / 'ONLINE').write_text('100\n')
            for key in ('TIME', 'LOST', 'STATUS'):
                (root / iface / key).write_text(env[key] + '\n')
            common = (ROOT / 'openwrt/libexec/common.sh').read_text()
            script = '\n'.join(line for line in (common + '\n' + STOCK + '\n' +
                             HELPER.read_text()).splitlines() if not line.startswith('. /'))
            script = script.replace('/var/lock/procd_mwan3.lock', 'lock')
            subprocess.run(['sh', '-c', script, 'test', iface, 'wwan5'], cwd=root,
                           env=env, check=True, timeout=4)
            calls = root / 'calls'
            self.assertEqual(calls.read_text() if calls.exists() else '', expected)

    def test_selected_members_and_delayed_confirmation(self):
        self.check_case('cell online\ncustom\n')
        self.check_case('cable online\ncustom\n', iface='cable', TIME='100', LATE='1', TABLE='12')

    def test_no_writes_without_current_confirmation_and_ownership(self):
        for case in (dict(iface='guest'), dict(MODE='observe'), dict(FAMILY='ipv6'),
                     dict(STATUS='offline'), dict(TARGET=''), dict(POLICY='online'), dict(TIME='99'),
                     dict(LOST='1'), dict(RACE='1'), dict(UP='0'), dict(LOCK='0'),
                     dict(ROUTE='other'), dict(LIVE='other'), dict(RUNNING='0')):
            with self.subTest(case=case):
                self.check_case(**case)

    def test_event_filter(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            hook = HOOK.read_text().split('setsid ')[0] + 'echo repair\n'
            hook = hook.replace('/var/run/', './')
            for file, value in [('mwan3/iface_state/cell', 'offline'),
                                ('mwan3track/cell/STATUS', 'online')]:
                (root / file).parent.mkdir(parents=True)
                (root / file).write_text(value)
            for action, first, expected in [('connected', '1', 'repair'), ('connected', '', ''),
                                            ('disconnected', '', 'repair'), ('ifdown', '', '')]:
                env = dict(os.environ, INTERFACE='cell', ACTION=action, FIRSTCONNECT=first)
                self.assertEqual(subprocess.check_output(['sh', '-c', hook], env=env,
                                 cwd=root, text=True).strip(), expected)


if __name__ == '__main__':
    unittest.main()
