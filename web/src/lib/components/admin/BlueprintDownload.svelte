<script lang="ts">
	import { apiDownloadBlob, apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { documentIssues, numberRanges, type BankQuestion, type Blueprint } from '#lib/utils/blueprint.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';

	/** Downloads the kisi-kisi that is safe to share: a PDF without any question. */
	const { path, name, questions, disabled = false, secondary = false, onfix }: {
		path: string; name: string; questions?: BankQuestion[]; disabled?: boolean; secondary?: boolean;
		/** Opens the editor. Leave out when the kisi-kisi cannot be changed here. */
		onfix?: () => void;
	} = $props();

	let busy = $state(false);
	let issues = $state.raw<ReturnType<typeof documentIssues>>();

	async function save() {
		busy = true;
		try {
			await apiDownloadBlob(path + '/document', `Kisi-kisi ${name}.pdf`);
			issues = undefined;
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Kisi-kisi belum bisa diunduh.'));
		} finally {
			busy = false;
		}
	}

	async function start() {
		busy = true;
		try {
			const list = questions ?? (await apiRequest<Blueprint>(path)).data.questions;
			const found = documentIssues(list);
			if (found.incomplete.length || found.copied.length) issues = found;
			else await save();
		} catch (err) {
			toastState.error(getErrorMessage(err, 'Kisi-kisi belum bisa diunduh.'));
		} finally {
			busy = false;
		}
	}
</script>

<Button size="sm" variant={secondary ? 'secondary' : 'primary'} {disabled} loading={busy && !issues} onclick={start}><Icon name="download" size={16} /> Unduh kisi-kisi</Button>

{#if issues}
	<Modal open title="Periksa dulu kisi-kisi ini" size="sm" onclose={() => (issues = undefined)}>
		<div class="grid gap-field">
			{#if issues.copied.length}
				<div>
					<p class="t-body font-semibold text-[var(--status-danger)]">Ada kalimat soal yang ikut tertulis</p>
					<p class="t-sm mt-1">Isian soal nomor {numberRanges(issues.copied)} menyalin kalimat soalnya. Ubah dulu sebelum kisi-kisi dibagikan ke siswa.</p>
				</div>
			{/if}
			{#if issues.incomplete.length}
				<div>
					<p class="t-body font-semibold">Belum lengkap</p>
					<p class="t-sm mt-1">Soal nomor {numberRanges(issues.incomplete)} masih punya isian yang kosong.</p>
				</div>
			{/if}
		</div>
		{#snippet footer()}
			<Button variant="secondary" size="sm" loading={busy} onclick={save}>Tetap unduh</Button>
			{#if onfix}<Button size="sm" disabled={busy} onclick={() => { issues = undefined; onfix(); }}>Perbaiki dulu</Button>{/if}
		{/snippet}
	</Modal>
{/if}
