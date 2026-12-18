import type { CheckFileInput, CheckFileResponse, FileResponse, UploadChunkResponse } from "#/contracts/file";
import { GLOBAL_CONFIG } from "@/global-config";
import apiClient from "../apiClient";

export type UploadedFile = FileResponse;

export enum FileApi {
	Upload = "/file/upload",
}

const upload = (file: File) => {
	const data = new FormData();
	data.append("file", file);
	return apiClient.post<UploadedFile>({
		url: FileApi.Upload,
		data,
		headers: { "Content-Type": "multipart/form-data" },
	});
};

/** The caller retains uploadId to resume; SHA-256 and actual size bind the session. */
const check = (data: CheckFileInput) => apiClient.post<CheckFileResponse>({ url: `${FileApi.Upload}/check`, data });
const uploadChunk = (uploadId: string, chunkIndex: number, chunk: Blob) => {
	const data = new FormData();
	data.append("uploadId", uploadId);
	data.append("chunkIndex", String(chunkIndex));
	data.append("file", chunk, "chunk");
	return apiClient.post<UploadChunkResponse>({
		url: `${FileApi.Upload}/chunk`,
		data,
		headers: { "Content-Type": "multipart/form-data" },
	});
};
const merge = (uploadId: string) =>
	apiClient.post<FileResponse>({ url: `${FileApi.Upload}/merge`, data: { uploadId }, timeout: 300_000 });

/** Only an API-local stored file URL may be fetched with the user's bearer token. */
export function privateFileDownloadPath(value: string): string | null {
	try {
		const base = new URL(GLOBAL_CONFIG.apiBaseUrl, window.location.origin);
		const candidate = new URL(value, window.location.origin);
		const prefix = `${base.pathname.replace(/\/$/, "")}/file/download/`;
		if (
			candidate.origin !== window.location.origin ||
			candidate.search ||
			candidate.hash ||
			!candidate.pathname.startsWith(prefix)
		)
			return null;
		const fileName = candidate.pathname.slice(prefix.length);
		if (!fileName || fileName.includes("/") || fileName.includes("%2f") || fileName.includes("%2F")) return null;
		return `/file/download/${fileName}`;
	} catch {
		return null;
	}
}

const loadPrivateImage = (downloadPath: string) =>
	apiClient.get<Blob>({ url: downloadPath, responseType: "blob", silent: true });

export default { upload, check, uploadChunk, merge, loadPrivateImage };
