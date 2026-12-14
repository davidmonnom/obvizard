// The tests replace only native IPC. Keep the generated enums and event names.
export { ChatStatus, JobStatus } from "../bindings/obvizard/internal/app/models.ts";
export const WorkspaceService = {};
export const ChatService = {};
export const ReviewService = {};
export const StorageService = {};
export const Browser = {};
export const Clipboard = {};
export const Create = { Events: {} };
const listeners = new Map();
export const Events = {
    On(name, listener) {
        listeners.set(name, listener);
        return () => listeners.delete(name);
    },
    emit(name, data) {
        listeners.get(name)?.({ data });
    },
};
