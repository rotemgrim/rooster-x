import {LitElement, html} from "lit";
import {customElement, property, state} from "lit/decorators.js";
import {type TorrentFile} from "../entity/TorrentFile";
import {IpcService} from "../services/ipc.service";
import "./TorrentFileCard";

/** The torrents of a movie or an episode. When it opens, it looks up the sizes of the ones saved without. */
@customElement("torrent-list")
export class TorrentList extends LitElement {
    @property() public torrents: TorrentFile[] = [];
    // The ones looked up, by torrent id. Kept here as the torrents are replaced when their peer counts are refreshed.
    @state() private sizes: Record<number, number> = {};

    public createRenderRoot() {
        return this;
    }

    protected firstUpdated() {
        if (this.torrents.every(t => t.size != null)) {
            return;
        }
        const {metaDataId, episodeId} = this.torrents[0];
        IpcService.getTorrentSizes({metaDataId, episodeId})
            .then(sizes => (this.sizes = sizes))
            .catch(err => console.error("could not get the torrent sizes", err));
    }

    public render() {
        return this.torrents.map(t => html`<torrent-file-card
            .torrentFile=${{...t, size: t.size ?? this.sizes[t.id]}}></torrent-file-card>`);
    }
}
