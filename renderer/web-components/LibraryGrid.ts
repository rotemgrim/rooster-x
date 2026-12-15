import {LitElement, html, nothing} from "lit";
import {customElement, property} from "lit/decorators.js";
import {repeat} from "lit/directives/repeat.js";
import {styleMap} from "lit/directives/style-map.js";
import {type LibraryGroup} from "../common/library";
import {type CardLayout, cardLayout} from "../common/layout";
import {type RoosterX} from "./RoosterX";
import "./VideoCard";

/** Where a group is in the scrolled content: from `startY` its header, from `rowsY` its rows of cards (none while collapsed). */
type GroupBox = LibraryGroup & {rows: number; startY: number; rowsY: number; endY: number};

/**
 * The library's cards, virtualized: only the rows near the viewport are
 * rendered, inside a container sized for the whole library. Each render lays
 * them out from the viewport's size and scroll position and publishes the card
 * sizes to the CSS, and a scroll or resize re-renders.
 */
@customElement("library-grid")
export class LibraryGrid extends LitElement {
    @property({attribute: false}) public rooster: RoosterX;
    @property({attribute: false}) public library: LibraryGroup[] = [];
    @property({type: Boolean}) public showDebug = false;

    /** Ids of the collapsed groups. */
    private collapsed = new Set<string>();
    private resizeObserver = new ResizeObserver(() => this.requestUpdate());

    constructor() {
        super();
        this.addEventListener("scroll", () => this.requestUpdate());
    }

    public createRenderRoot() {
        return this;
    }

    public focusCards() {
        this.querySelector<HTMLElement>(".videos")?.focus();
    }

    /**
     * Gives (or takes back) an item's poster the view-transition-name that the
     * details panel's poster also has, so a view transition morphs one into
     * the other. An item in several groups gets it on its first card.
     */
    public markPoster(id: number, on: boolean) {
        this.querySelector(`video-card[data-id="${id}"] .poster img`)?.classList.toggle("video-poster-card-trans", on);
    }

    /** Scrolls to an item's card so that it renders; to the first one if the item is in several groups. */
    public scrollToItem(id: number) {
        const layout = cardLayout(this.clientWidth);
        for (const {items, startY} of this.groupBoxes(layout)) {
            const idx = items.findIndex(m => m.id === id);
            if (idx >= 0) {
                this.scrollTo({top: startY + Math.floor(idx / layout.perRow) * layout.rowHeight});
                return;
            }
        }
    }

    connectedCallback() {
        super.connectedCallback();
        this.resizeObserver.observe(this);
    }

    disconnectedCallback() {
        super.disconnectedCallback();
        this.resizeObserver.disconnect();
    }

    /** Stacks the groups: each is a header, if it has a title, and its rows with a gap above and below each. */
    private groupBoxes({perRow, rowHeight, gap, headerHeight}: CardLayout): GroupBox[] {
        let y = 0;
        return this.library.map(group => {
            const startY = y;
            const rowsY = startY + (group.title === null ? 0 : headerHeight) + gap;
            const rows = this.collapsed.has(group.id) ? 0 : Math.ceil(group.items.length / perRow);
            y = rowsY + rows * rowHeight;
            return {...group, rows, startY, rowsY, endY: y};
        });
    }

    private toggleGroup(id: string) {
        if (!this.collapsed.delete(id)) {
            this.collapsed.add(id);
        }
        this.requestUpdate();
    }

    private header({id, title}: GroupBox, zIndex: number) {
        return html`<div class="group-header" style="z-index: ${zIndex}">
            <div @click=${() => this.toggleGroup(id)} class="material-icons">
                ${this.collapsed.has(id) ? "chevron_right" : "keyboard_arrow_down"}
            </div>
            &nbsp;
            <a href="#${id}">${title}</a>
        </div>`;
    }

    /** The group's rows between `from` and `to`, in a box sized for all of them. */
    private rows({id, items, rows, rowsY}: GroupBox, from: number, to: number, {perRow, rowHeight, gap}: CardLayout) {
        const rowAt = (y: number) => Math.max(0, Math.min(rows, (y - rowsY) / rowHeight));
        const first = Math.floor(rowAt(from));
        const end = Math.ceil(rowAt(to));
        return html`<div id=${id} class="group"
            style=${styleMap({height: `${gap + rows * rowHeight}px`, paddingTop: `${gap + first * rowHeight}px`})}>
            ${repeat(
                items.slice(first * perRow, end * perRow),
                // keyed, so that scrolling adds and removes cards instead of refilling every card in place
                v => v.id,
                v => html`<video-card data-id=${v.id} .video=${v} .rooster=${this.rooster} .showDebug=${this.showDebug}></video-card>`,
            )}
        </div>`;
    }

    public render() {
        const layout = cardLayout(this.clientWidth);
        const boxes = this.groupBoxes(layout);
        const contentHeight = boxes.at(-1)?.endY ?? 0;

        // if the content just got shorter, the browser is about to scroll up to its end
        const top = Math.min(this.scrollTop, contentHeight - this.clientHeight);
        // render a screen above and below the viewport too
        const from = top - this.clientHeight;
        const to = top + 2 * this.clientHeight;
        // the groups next to one in range too: their headers stick to the edges of the screen
        const visible = boxes.filter((b, i) => (boxes[i - 1] ?? b).startY <= to && (boxes[i + 1] ?? b).endY >= from);
        // of the headers stuck to the top the last one shows, of those stuck to the bottom the first
        const middle = top + this.clientHeight / 2;
        const zIndex = (b: GroupBox, i: number) => (b.startY < middle ? i + 1 : visible.length - i);

        return html`<div class="videos" tabindex="0"
            style=${styleMap({
                // the CSS sizes the cards and headers by the layout that placed them
                "--card-w": `${layout.width}px`,
                "--card-h": `${layout.height}px`,
                "--card-gap": `${layout.gap}px`,
                "--group-header-h": `${layout.headerHeight}px`,
                width: `${layout.rowWidth}px`,
                height: `${contentHeight}px`,
                paddingTop: `${visible[0]?.startY ?? 0}px`,
            })}>
            ${repeat(visible, b => b.id, (b, i) => html`
                ${b.title === null ? nothing : this.header(b, zIndex(b, i))}
                ${this.rows(b, from, to, layout)}`)}
            <button class="goTop" @click=${() => this.scrollTo({top: 0, behavior: "smooth"})}> arrow_circle_up </button>
        </div>`;
    }
}
