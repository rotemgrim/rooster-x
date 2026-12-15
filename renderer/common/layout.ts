/** Screens this narrow get the phone layout. styles/mobile.css uses the same breakpoint. */
export const PHONE_QUERY = "(max-width: 700px)";

export const isPhone = () => window.matchMedia(PHONE_QUERY).matches;

/** Sizes in the library grid, in px: a poster, the spacing around it, and a group's header. */
export interface CardLayout {
    width: number;
    height: number;
    gap: number;
    /** A row of posters and the gap below it. */
    rowHeight: number;
    perRow: number;
    /** The posters of a full row and the gaps between them. */
    rowWidth: number;
    headerHeight: number;
}

const POSTER_WIDTH = 224;
const POSTER_HEIGHT = 314;
const PHONE_COLUMNS = 3;
// What a header's title (desktop) or icon (phone) and its padding take.
const HEADER_HEIGHT = 32;
const PHONE_HEADER_HEIGHT = 28;

/** The grid's sizes when it has `available` px for a row. */
export function cardLayout(available: number): CardLayout {
    if (isPhone()) {
        const gap = 8;
        // the gap also pads both edges of the row
        const width = Math.max(0, Math.floor((available - (PHONE_COLUMNS + 1) * gap) / PHONE_COLUMNS));
        const height = Math.round((width * POSTER_HEIGHT) / POSTER_WIDTH);
        return withRows({width, height, gap, perRow: PHONE_COLUMNS, headerHeight: PHONE_HEADER_HEIGHT});
    }
    const gap = 22.4;
    // the last poster in a row needs no gap after it
    const perRow = Math.max(1, Math.floor((available + gap) / (POSTER_WIDTH + gap)));
    return withRows({width: POSTER_WIDTH, height: POSTER_HEIGHT, gap, perRow, headerHeight: HEADER_HEIGHT});
}

/** Adds the sizes of a row, which follow from the rest. */
function withRows(sizes: Omit<CardLayout, "rowHeight" | "rowWidth">): CardLayout {
    const {width, height, gap, perRow} = sizes;
    return {...sizes, rowHeight: height + gap, rowWidth: perRow * (width + gap) - gap};
}
