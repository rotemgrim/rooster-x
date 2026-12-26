import {html} from "lit";
import {formatBytes} from "../common/commonUtils";

interface IRelease {
    resolution?: string;
    audio?: string;
    /** the source: WEB-DL, BluRay, … */
    quality?: string;
    /** bytes */
    size?: number | null;
}

/** What a file's or torrent's line says of its release, a chip for each thing known. */
export function releaseChips({resolution, audio, quality, size}: IRelease) {
    return html`${resolution ? html`<div class="resolution ${resolutionTier(resolution)}">${resolution}</div>` : ""}
        ${audio ? html`<div class="audio">${audio}</div>` : ""}
        ${quality ? html`<div class="quality ${qualityTier(quality)}">${quality}</div>` : ""}
        ${size ? html`<div class="size">${formatBytes(size)}</div>` : ""}`;
}

/**
 * Map a release-quality string (WEB-DL, BluRay, TS, HDTV, …) to a CSS
 * tier class so styling can communicate source quality at a glance.
 */
function qualityTier(q: string): string {
    const v = q.toUpperCase().replace(/[\s._-]/g, "");
    if (/(BLURAY|BDRIP|BRRIP|REMUX|UHD)/.test(v)) return "tier-great";
    if (/(WEBDL|WEBRIP|WEB)/.test(v)) return "tier-good";
    if (/(HDTV|HDRIP|DVDRIP|DVD|PDTV)/.test(v)) return "tier-ok";
    if (/(HDTS|TS|CAM|TC|TELESYNC|TELECINE|SCREENER|SCR)/.test(v)) return "tier-bad";
    return "";
}

/**
 * Map a resolution string (2160p, 1080p, 720p, …) to a tier class so the
 * chip color reflects picture quality. 1080p uses the default chip color.
 */
function resolutionTier(r: string): string {
    const v = r.toUpperCase().replace(/[\s._-]/g, "");
    if (/(4320P|8K)/.test(v)) return "res-8k";
    if (/(2160P|4K|UHD)/.test(v)) return "res-4k";
    if (/720P/.test(v)) return "res-720";
    if (/(480P|576P|SD)/.test(v)) return "res-sd";
    return "";
}
