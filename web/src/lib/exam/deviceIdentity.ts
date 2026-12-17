const DEVICE_ID_KEY = 'aether_device_id_v1';
const PROBE_PREFIX = 'aether_exam_storage_check:';

type DeviceStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

export function createDeviceIdentity(getStorage: () => DeviceStorage | null, generate: () => string) {
	let pageId = '';

	function get(): string {
		if (pageId) return pageId;
		try {
			const stored = getStorage()?.getItem(DEVICE_ID_KEY)?.trim();
			if (stored && stored.length >= 8) return (pageId = stored);
		} catch { /* Exam start will report unavailable storage. */ }
		pageId = generate();
		try {
			getStorage()?.setItem(DEVICE_ID_KEY, pageId);
		} catch { /* Keep the same ID on this page even if storage fails. */ }
		return pageId;
	}

	function readyForStart(): boolean {
		const id = get();
		const key = PROBE_PREFIX + id;
		try {
			const storage = getStorage();
			if (!storage) return false;
			storage.setItem(DEVICE_ID_KEY, id);
			// Verify real space for the small attempt record, not just readability.
			// The eventual quiz submission can be larger; its save still has to be checked.
			const value = 'x'.repeat(2048);
			try {
				storage.setItem(key, value);
				return storage.getItem(key) === value && storage.getItem(DEVICE_ID_KEY) === id;
			} finally {
				storage.removeItem(key);
			}
		} catch {
			return false;
		}
	}

	return { get, readyForStart };
}
