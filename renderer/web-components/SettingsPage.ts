
import {LitElement, html} from "lit";
import {customElement, property} from "lit/decorators.js";
import {RoosterX} from "./RoosterX";
import {IpcService} from "../services/ipc.service";
import "./UserProfiles";
import "./ActiveStreams";
import {loggedInUser} from "../common/session";

@customElement("settings-page")
export class SettingsPage extends LitElement {

    @property({attribute: false}) public rooster: RoosterX;

    public createRenderRoot() {
        return this;
    }

    private close() {
        this.rooster.closeSidePanel();
    }

    public render() {
        return html`<div class="page settings-page">
            <div class="page-top">
                <h1>Settings</h1>
                <div class="close" @click=${this.close}>X</div>
            </div>
            <div class="page-body">
                <section class="ghost-card settings-card">
                    <h2>Library</h2>
                    <div class="settings-action">
                        <div>
                            <h3>Full system sweep</h3>
                            <p class="hint">Scans your media folders again.</p>
                        </div>
                        <button class="ghost-btn" @click=${() => IpcService.fullFilesScan()}>Sweep</button>
                    </div>
                    <div class="settings-action">
                        <div>
                            <h3>Sync torrents</h3>
                            <p class="hint">Fetches the latest torrents again.</p>
                        </div>
                        <button class="ghost-btn" @click=${() => IpcService.syncTorrents()}>Sync</button>
                    </div>
                </section>
                ${loggedInUser().isAdmin ? html`<section class="ghost-card settings-card">
                    <h2>Streaming</h2>
                    <active-streams></active-streams>
                </section>
                <section class="ghost-card settings-card">
                    <h2>Users</h2>
                    <p class="hint">Profiles with an age limit only see movies and series rated for their age (nothing
                        unrated) and have no Downloads.</p>
                    <user-profiles></user-profiles>
                </section>` : ""}
            </div>
        </div>`;
    }
}
