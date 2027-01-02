// the two map images: the minimap, and the heat render over it

import { setLoading } from "./status.ts";

const tankmap = document.getElementById("tankmap") as unknown as SVGImageElement;
const heatImage = document.getElementById("heat") as unknown as SVGImageElement;
const brightnessSlider = document.getElementById("tankmapBrightnessSlider") as HTMLInputElement;

export type Heat = { params: URLSearchParams; w: number; h: number; url: string };

// heat is the heat image on the map with the query that made it, or null
export let heat: Heat | null = null;
let heatLoad = 0;

export function showBrightness() {
	tankmap.style.filter = `brightness(${brightnessSlider.value}%)`;
}
brightnessSlider.addEventListener("input", showBrightness);

function clearHeat() {
	if (heat != null) {
		URL.revokeObjectURL(heat.url);
		heat = null;
		heatImage.removeAttribute("href");
	}
}

export function showMinimap(level: string) {
	if (heat?.params.get("level") != level) {
		clearHeat();
	}
	const btn = document.querySelector<HTMLButtonElement>(`#levelSelector button[data-level="${CSS.escape(level)}"]`);
	tankmap.setAttribute("href", btn?.dataset.minimap ?? "/minimap/2048/" + level + ".png");
}

// loadHeat returns false when the server gives no image
export async function loadHeat(params: URLSearchParams): Promise<boolean> {
	const load = ++heatLoad;
	const probe = new Image();
	setLoading("heat", true);
	try {
		const resp = await fetch("/render/heat?" + params.toString());
		if (resp.status != 200) {
			throw "resp not ok";
		}
		probe.src = URL.createObjectURL(await resp.blob());
		// a 204 answer carries no image, so this rejects
		await probe.decode();
	} catch {
		if (probe.src != "") {
			URL.revokeObjectURL(probe.src);
		}
		if (load != heatLoad) {
			return false;
		}
		// the old heat does not agree with the form values of this load
		clearHeat();
		setLoading("heat", false);
		return false;
	}
	if (load != heatLoad) {
		URL.revokeObjectURL(probe.src);
		return true;
	}
	if (heat != null) {
		URL.revokeObjectURL(heat.url);
	}
	heat = { params, w: probe.naturalWidth, h: probe.naturalHeight, url: probe.src };
	heatImage.setAttribute("href", heat.url);
	setLoading("heat", false);
	return true;
}
