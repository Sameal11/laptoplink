// LaptopLink: a Quick Settings toggle (the panel menu next to Wi-Fi and Bluetooth).
// On = the laptoplink agent runs and phones can connect. Off = the agent is stopped.
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import GObject from 'gi://GObject';

import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import {QuickMenuToggle, SystemIndicator} from 'resource:///org/gnome/shell/ui/quickSettings.js';

const UNIT = 'laptoplink-agent.service';

function run(argv) {
    try {
        Gio.Subprocess.new(argv, Gio.SubprocessFlags.NONE);
    } catch (e) {
        console.error(`laptoplink: cannot run ${argv.join(' ')}: ${e}`);
    }
}

function isActive(callback) {
    try {
        const proc = Gio.Subprocess.new(['systemctl', '--user', 'is-active', UNIT],
            Gio.SubprocessFlags.STDOUT_PIPE | Gio.SubprocessFlags.STDERR_SILENCE);
        proc.communicate_utf8_async(null, null, (p, res) => {
            try {
                const [, out] = p.communicate_utf8_finish(res);
                callback(out.trim() === 'active');
            } catch (e) {
                callback(false);
            }
        });
    } catch (e) {
        callback(false);
    }
}

const LaptopLinkToggle = GObject.registerClass(
class LaptopLinkToggle extends QuickMenuToggle {
    _init() {
        super._init({
            title: 'LaptopLink',
            subtitle: 'Off',
            iconName: 'phone-symbolic',
            toggleMode: true,
        });
        this.menu.setHeader('phone-symbolic', 'LaptopLink', 'Phone link');
        this.menu.addAction('Open Control Center', () => run(['laptoplink']));
        this.menu.addAction('Pair a new phone', () => run(['laptoplink', 'pair']));

        this.connect('clicked', () => {
            // toggleMode has already flipped `checked`; make the agent match it.
            run(['systemctl', '--user', this.checked ? 'start' : 'stop', UNIT]);
            this._setSubtitle(this.checked);
            GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, 2, () => { this.refresh(); return GLib.SOURCE_REMOVE; });
        });
    }

    _setSubtitle(on) {
        this.subtitle = on ? 'On' : 'Off';
    }

    refresh(onState) {
        isActive(active => {
            this.set_checked(active);
            this._setSubtitle(active);
            if (onState)
                onState(active);
        });
    }
});

const LaptopLinkIndicator = GObject.registerClass(
class LaptopLinkIndicator extends SystemIndicator {
    _init() {
        super._init();
        this._indicator = this._addIndicator();
        this._indicator.iconName = 'phone-symbolic';
        this._toggle = new LaptopLinkToggle();
        this.quickSettingsItems.push(this._toggle);
        this._refresh();
        this._timer = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, 5, () => { this._refresh(); return GLib.SOURCE_CONTINUE; });
    }

    _refresh() {
        this._toggle.refresh(active => { this._indicator.visible = active; });
    }

    destroy() {
        if (this._timer) {
            GLib.source_remove(this._timer);
            this._timer = 0;
        }
        this.quickSettingsItems.forEach(item => item.destroy());
        super.destroy();
    }
});

export default class LaptopLinkExtension extends Extension {
    enable() {
        this._indicator = new LaptopLinkIndicator();
        Main.panel.statusArea.quickSettings.addExternalIndicator(this._indicator);
    }

    disable() {
        this._indicator?.destroy();
        this._indicator = null;
    }
}
