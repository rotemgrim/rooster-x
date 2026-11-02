import {LitElement, html, nothing} from "lit";
import {customElement, state} from "lit/decorators.js";
import {IpcService, type IStream} from "../services/ipc.service";
import {formatBytes, formatClock, formatDuration, formatSpeed} from "../common/commonUtils";

const REFRESH_MS = 2000;

const KINDS: Record<IStream["kind"], {icon: string; label: string}> = {
    file: {icon: "movie", label: "Library file"},
    torrent: {icon: "downloading", label: "Torrent"},
    live: {icon: "live_tv", label: "Live TV"},
    mpv: {icon: "smart_display", label: "mpv"},
};

/** What the server streams right now, for the settings page; refreshes while shown. */
@customElement("active-streams")
export class ActiveStreams extends LitElement {

    @state() private streams: IStream[] | null = null;
    @state() private error = "";
    private timer = 0;

    public createRenderRoot() {
        return this;
    }

    public connectedCallback() {
        super.connectedCallback();
        this.refresh();
        this.timer = window.setInterval(() => this.refresh(), REFRESH_MS);
    }

    public disconnectedCallback() {
        super.disconnectedCallback();
        window.clearInterval(this.timer);
    }

    private refresh() {
        IpcService.getStreams()
            .then(streams => {
                this.streams = streams;
                this.error = "";
            })
            .catch(e => this.error = String(e));
    }

    private renderStream(s: IStream) {
        const kind = KINDS[s.kind];
        const since = formatDuration((Date.now() - Date.parse(s.started)) / 1000);
        const details = s.kind === "mpv"
            ? [s.duration ? `${formatClock(s.position ?? 0)} / ${formatClock(s.duration)}` : "", s.paused ? "paused" : ""]
            : [formatSpeed(s.rate), `${formatBytes(s.bytesSent)} sent`];
        return html`<li>
            <i class="material-icons" title=${kind.label}>${kind.icon}</i>
            <div class="stream-text">
                <span class="stream-title" title=${s.title}>${s.title}</span>
                <span class="hint">${[kind.label, s.device, s.user, ...details, `for ${since}`].filter(Boolean).join(" · ")}</span>
            </div>
        </li>`;
    }

    public render() {
        if (this.error) {
            return html`<p class="error">${this.error}</p>`;
        }
        if (!this.streams) {
            return nothing;
        }
        if (this.streams.length === 0) {
            return html`<p class="hint">Nothing is streaming right now.</p>`;
        }
        return html`<ul class="active-streams">${this.streams.map(s => this.renderStream(s))}</ul>`;
    }
}
