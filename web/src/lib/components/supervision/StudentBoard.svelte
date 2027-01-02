<script lang="ts">
	import type { Snippet } from 'svelte';
	import { apiRequest } from '#lib/api/client.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { ForceSubmitResponseData, LiveStudentStatus, StudentLiveState } from '#lib/types/api.js';
	import { autoCollectedText, hasSavedAnswers, savedAnswersText } from '#lib/exam/unsentAnswers.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import { formatScore, type SchoolTimezone } from '#lib/utils/format.js';
	import { subjectHue } from '#lib/utils/subject.js';
	import Avatar from '#lib/components/ui/Avatar.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ConfirmDialog from '#lib/components/ui/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge, { type StatusTone } from '#lib/components/ui/StatusBadge.svelte';

	/**
	 * The students of one exam with every action a supervisor has. Renders its cards without a
	 * wrapper so the page decides their order. Mount it again for another exam.
	 */
	interface Props {
		students: ReadonlyArray<LiveStudentStatus>;
		sessionId: number;
		/** Where the actions go: the supervisor's room, or the quiz of a teacher. */
		base?: string;
		/** In a makeup exam the students sit different subjects. */
		makeup?: boolean;
		/** Names the room of each student, when more than one room is shown. */
		showRoom?: boolean;
		canAct: boolean;
		zone?: SchoolTimezone | null;
		loading?: boolean;
		emptyHint?: string;
		/** Reloads the students after an action. */
		onchanged: () => Promise<void>;
		/** Stands between the students who need help and the list. */
		notice?: Snippet;
	}

	let {
		students,
		sessionId,
		base = '/supervisor',
		makeup = false,
		showRoom = false,
		canAct,
		zone,
		loading = false,
		emptyHint = 'Pastikan siswa sudah dimasukkan ke kelas dan ruang untuk jadwal ujian ini.',
		onchanged,
		notice
	}: Props = $props();

	// Every way to end an exam for a student, in the words of its dialog.
	const ending: Record<ForceSubmitResponseData['mode'], { title: string; confirm: string }> = {
		trigger: { title: 'Kumpulkan jawaban sekarang?', confirm: 'Kumpulkan jawaban' },
		saved: { title: 'Kumpulkan jawaban yang tersimpan?', confirm: 'Kumpulkan jawaban' },
		close: { title: 'Akhiri tanpa jawaban?', confirm: 'Akhiri tanpa jawaban' }
	};

	type FilterMode = 'all' | StudentLiveState;

	let searchQuery = $state('');
	let statusFilter = $state<FilterMode>('all');
	let actionsFor = $state<number | null>(null);
	const selectedStudent = $derived(students.find((s) => s.id === actionsFor));

	let confirmAction = $state<{
		type: 'unlock' | 'reset';
		student: LiveStudentStatus;
	} | null>(null);
	let forceSubmitTarget = $state<LiveStudentStatus | null>(null);
	let forceSubmitMode = $state<ForceSubmitResponseData['mode']>('trigger');
	let transferTarget = $state<LiveStudentStatus | null>(null);
	let transferReason = $state('');
	let actionLoading = $state(false);

	// Locked students are listed only under "Perlu dibantu", so the filters skip them.
	const filterOptions: ReadonlyArray<{ value: FilterMode; label: string }> = [
		{ value: 'all', label: 'Semua' },
		{ value: 'in_progress', label: 'Mengerjakan' },
		{ value: 'submitted', label: 'Selesai' },
		{ value: 'not_logged_in', label: 'Belum masuk' },
		{ value: 'closed_no_submission', label: 'Diakhiri tanpa jawaban' }
	];

	const needsHelp = (s: LiveStudentStatus): boolean => s.locked && s.status !== 'submitted';
	const actionable = (s: LiveStudentStatus): boolean => s.is_logged_in && s.status !== 'submitted';
	const helpList = $derived(students.filter(needsHelp));
	const calmList = $derived(students.filter((s) => !needsHelp(s)));

	const counts = $derived.by(() => {
		const tally: Record<FilterMode, number> = {
			all: calmList.length, not_logged_in: 0, in_progress: 0, locked: 0, submitted: 0, closed_no_submission: 0
		};
		for (const student of calmList) tally[student.status]++;
		return tally;
	});

	const searchTerm = $derived(searchQuery.trim().toLowerCase());

	function matchesSearch(s: LiveStudentStatus): boolean {
		return (
			s.nama_peserta.toLowerCase().includes(searchTerm) ||
			s.no_id.toLowerCase().includes(searchTerm) ||
			s.nama_kelas.toLowerCase().includes(searchTerm) ||
			(makeup && (s.nama_mapel ?? '').toLowerCase().includes(searchTerm)) ||
			roomOf(s).toLowerCase().includes(searchTerm)
		);
	}

	const filteredStudents = $derived(
		calmList.filter((s) => (statusFilter === 'all' || s.status === statusFilter) && matchesSearch(s))
	);
	// Search also reports matches that are listed under "Perlu dibantu".
	const helpMatches = $derived(searchTerm ? helpList.filter(matchesSearch).length : 0);

	function statusLabel(state: StudentLiveState): string {
		switch (state) {
			case 'in_progress':
				return 'Mengerjakan';
			case 'locked':
				return 'Terkunci';
			case 'submitted':
				return 'Selesai';
			case 'closed_no_submission':
				return 'Diakhiri tanpa jawaban';
			default:
				return 'Belum masuk';
		}
	}

	const statusTone: Record<StudentLiveState, StatusTone> = {
		in_progress: 'accent',
		locked: 'warning',
		submitted: 'success',
		closed_no_submission: 'warning',
		not_logged_in: 'neutral'
	};

	const share = $derived([
		{ key: 'submitted', label: 'Selesai', count: counts.submitted },
		{ key: 'working', label: 'Mengerjakan', count: counts.in_progress },
		{ key: 'help', label: 'Perlu dibantu', count: helpList.length },
		{ key: 'closed', label: 'Diakhiri tanpa jawaban', count: counts.closed_no_submission },
		{ key: 'absent', label: 'Belum masuk', count: counts.not_logged_in }
	].filter((part) => part.count > 0));

	// Scores stay hidden until asked for, and hide again whenever the page is opened.
	let showScores = $state(false);
	const ability = $derived(students.some((s) => s.ability));
	const hasScores = $derived(students.some((s) => scoreText(s)));
	function scoreText(s: LiveStudentStatus): string {
		if (s.ability) return s.ability.title;
		if (!s.awaiting_correction) return formatScore(s.nilai);
		return formatScore(s.nilai_sementara) || 'Menunggu koreksi';
	}

	function roomOf(s: LiveStudentStatus): string {
		if (!showRoom) return '';
		return s.placement === 'no_room' ? 'Belum punya ruang' : (s.nama_ruang ?? '');
	}

	function openAction(student: LiveStudentStatus, type: 'unlock' | 'reset' | 'transfer' | ForceSubmitResponseData['mode']): void {
		actionsFor = null;
		const target = { ...student, session_id: student.session_id ?? sessionId };
		if (type === 'transfer') openTransfer(target);
		else if (type === 'trigger' || type === 'close' || type === 'saved') openForceSubmit(target, type);
		else confirmAction = { type, student: target };
	}

	function targetCurrent(student: LiveStudentStatus): boolean {
		return canAct && (makeup || student.session_id === sessionId) &&
			students.some((s) => s.id === student.id && (s.session_id ?? sessionId) === student.session_id && s.is_logged_in && s.status !== 'submitted');
	}

	async function executeConfirmAction(): Promise<void> {
		if (!confirmAction || actionLoading) return;
		if (!targetCurrent(confirmAction.student)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		const { type, student } = confirmAction;
		actionLoading = true;
		try {
			const endpoint = base + (type === 'unlock' ? '/unlock' : '/reset');
			await apiRequest(endpoint, {
				method: 'POST',
				body: {
					peserta_id: student.id,
					session_id: student.session_id ?? sessionId,
					mapel_id: student.mapel_id ?? 0
				}
			});
			toastState.success(
				type === 'unlock'
					? `Kunci ${student.nama_peserta} sudah dibuka.`
					: `Ujian ${student.nama_peserta} diulang dari awal.`
			);
			confirmAction = null;
			await onchanged();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Tindakan tidak dapat dijalankan.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	function openTransfer(student: LiveStudentStatus): void {
		transferTarget = student;
		transferReason = '';
	}

	async function executeTransferDevice(): Promise<void> {
		if (!transferTarget || actionLoading) return;
		if (!targetCurrent(transferTarget)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		const reason = transferReason.trim();
		if (!reason) {
			toastState.error('Isi alasan pindah perangkat.');
			return;
		}
		actionLoading = true;
		try {
			await apiRequest(base + '/transfer-device', {
				method: 'POST',
				body: {
					peserta_id: transferTarget.id,
					session_id: transferTarget.session_id ?? sessionId,
					reason
				}
			});
			toastState.success(
				`${transferTarget.nama_peserta} dapat masuk di perangkat baru.`
			);
			transferTarget = null;
			transferReason = '';
			await onchanged();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal memindahkan perangkat.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}

	function openForceSubmit(student: LiveStudentStatus, mode: ForceSubmitResponseData['mode']): void {
		forceSubmitTarget = student;
		forceSubmitMode = mode;
	}

	async function executeForceSubmit(): Promise<void> {
		if (!forceSubmitTarget || actionLoading) return;
		if (!targetCurrent(forceSubmitTarget)) {
			toastState.warning('Status siswa berubah. Periksa kembali daftar siswa.');
			return;
		}
		actionLoading = true;
		try {
			const res = await apiRequest<ForceSubmitResponseData>(base + '/force-submit', {
				method: 'POST',
				body: {
					peserta_id: forceSubmitTarget.id,
					session_id: forceSubmitTarget.session_id ?? sessionId,
					mode: forceSubmitMode
				}
			});
			if (forceSubmitMode === 'trigger') {
				toastState.success(`Perintah dikirim ke perangkat ${forceSubmitTarget.nama_peserta}. Tunggu status selesai.`);
			} else if (forceSubmitMode === 'saved') {
				toastState.success(`Jawaban ${forceSubmitTarget.nama_peserta} yang tersimpan sudah dikumpulkan.`);
			} else if (res.data?.has_server_submission) {
				toastState.success(
					`Ujian ${forceSubmitTarget.nama_peserta} diakhiri. Jawabannya sudah diterima (${res.data.receipt_id || 'tersimpan'}).`
				);
			} else if (hasSavedAnswers(forceSubmitTarget)) {
				toastState.success(`Ujian ${forceSubmitTarget.nama_peserta} diakhiri. Jawaban yang tersimpan menunggu diperiksa.`);
			} else {
				toastState.warning(
					`Ujian ${forceSubmitTarget.nama_peserta} diakhiri tanpa jawaban.`
				);
			}
			forceSubmitTarget = null;
			await onchanged();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Permintaan tidak dapat diproses.', 'supervisor'));
		} finally {
			actionLoading = false;
		}
	}
</script>

{#if !loading && helpList.length > 0}
	<section aria-labelledby="help-heading" class="card help">
		<h2 id="help-heading" class="card-title"><Icon name="lock" size={16} /> Perlu dibantu <span class="tabular">{helpList.length}</span></h2>
		<ul>
			{#each helpList as s (s.id)}
				{#snippet who()}
					<Avatar name={s.nama_peserta} />
					<span class="min-w-0">
						<span class="t-body block font-medium">{s.nama_peserta}</span>
						<span class="t-sm block text-[var(--text-muted)]">{[s.no_id, s.nama_kelas, makeup && s.nama_mapel, roomOf(s)].filter(Boolean).join(', ')}</span>
						<span class="t-sm block font-medium text-[var(--status-warning)]">Terkunci{s.tab_switches > 0 ? `, ${s.tab_switches} kali keluar layar` : ''}</span>
					</span>
				{/snippet}
				<li class="flex items-center justify-between gap-3">
					{#if actionable(s)}
						<button type="button" class="flex min-h-11 min-w-0 flex-1 items-center gap-3 rounded-lg text-left disabled:opacity-60" disabled={!canAct} onclick={() => (actionsFor = s.id)} aria-label={`Tindakan lain untuk ${s.nama_peserta}`}>{@render who()}</button>
					{:else}
						<div class="flex min-w-0 flex-1 items-center gap-3">{@render who()}</div>
					{/if}
					<Button disabled={!canAct} onclick={() => openAction(s, 'unlock')} aria-label={'Buka kunci ' + s.nama_peserta}>
						<Icon name="unlock" size={16} /> Buka kunci
					</Button>
				</li>
			{/each}
		</ul>
	</section>
{/if}

{@render notice?.()}

{#if loading}
	<Spinner label="Memuat status siswa…" />
{:else}
	<section aria-label="Daftar siswa" class="card overflow-hidden">
		{#if students.length}
			<div class="progress">
				<div class="bar" aria-hidden="true">
					{#each share as part (part.key)}<span class={part.key} style:flex-grow={part.count}></span>{/each}
				</div>
				<ul class="legend">
					{#each share as part (part.key)}<li><span class="key {part.key}" aria-hidden="true"></span>{part.label} <strong class="tabular">{part.count}</strong></li>{/each}
				</ul>
			</div>
		{/if}
		<div class="filters">
		<div class="relative">
			<Icon name="search" size={17} class="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-[var(--text-muted)]" />
			<input
				type="search"
				bind:value={searchQuery}
				aria-label="Cari nama, nomor, atau kelas"
				placeholder="Cari siswa"
				enterkeyhint="search"
				class="t-body h-10 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-3 pl-10 placeholder:text-[var(--text-muted)] pointer-coarse:h-11"
			/>
		</div>
		<div class="flex flex-wrap gap-1" role="group" aria-label="Filter status siswa">
			{#each filterOptions as option (option.value)}
				{#if option.value === 'all' || counts[option.value] > 0 || statusFilter === option.value}
					<button type="button" aria-pressed={statusFilter === option.value} onclick={() => (statusFilter = option.value)}
						class="ui-transition pressable t-sm min-h-9 rounded-lg px-3 font-medium pointer-coarse:min-h-11 {statusFilter === option.value
							? 'bg-[var(--accent-soft)] text-[var(--accent)]'
							: 'text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]'}">
						{option.label} <span class="tabular ml-0.5 opacity-70">{counts[option.value]}</span>
					</button>
				{/if}
			{/each}
		</div>
		{#if hasScores}
			<Button variant="secondary" size="sm" class="show-scores" aria-pressed={showScores} onclick={() => (showScores = !showScores)}>
				<Icon name={showScores ? 'eye-off' : 'eye'} size={16} /> {showScores ? 'Sembunyikan' : 'Tampilkan'} {ability ? 'hasil' : 'nilai'}
			</Button>
		{/if}
		</div>

		{#if helpMatches > 0}
			<p class="t-sm px-5 pb-3 text-[var(--text-secondary)]" role="status">Ada {helpMatches} siswa yang cocok di bagian Perlu dibantu.</p>
		{/if}

		{#if students.length === 0}
			<EmptyState icon="users" title="Belum ada siswa di jadwal ini" description={emptyHint} />
		{:else if filteredStudents.length === 0 && helpMatches > 0}
			<!-- The note above already says where the matches are. -->
		{:else if calmList.length === 0}
			<p class="t-body px-5 pb-5 text-[var(--text-muted)]">Semua siswa di jadwal ini ada di bagian Perlu dibantu.</p>
		{:else if filteredStudents.length === 0}
			<EmptyState icon="search" title="Tidak ada siswa yang cocok" description="Ubah kata pencarian atau pilih status lain." />
		{:else}
			<div class="row head t-sm font-medium text-[var(--text-muted)]" aria-hidden="true">
				<span class="who">Siswa</span><span class="class">{makeup ? 'Mapel dan kelas' : showRoom ? 'Kelas dan ruang' : 'Kelas'}</span><span class="state">Status</span><span class="exits">Keluar layar</span>{#if showScores}<span class="score">{ability ? 'Hasil' : 'Nilai'}</span>{/if}
			</div>
			<ul class="divide-y divide-[var(--border-default)] border-t border-[var(--border-default)]">
				{#each filteredStudents as s (s.id)}
					{#snippet cells()}
						<span class="who"><Avatar name={s.nama_peserta} /><span class="min-w-0"><span class="t-body block font-medium">{s.nama_peserta}</span><span class="t-sm tabular block text-[var(--text-muted)]">{s.no_id}</span></span></span>
						<span class="class t-sm text-[var(--text-muted)]">{#if makeup && s.nama_mapel}<span class="subject-tint chip" style:--hue={subjectHue(s.nama_mapel)}>{s.nama_mapel}</span>{/if}<span class="inline-block">{s.nama_kelas}</span>{#if roomOf(s)}<span class="md:hidden">,&nbsp;</span><span class="md:block {s.placement ? 'font-medium text-[var(--status-warning)]' : ''}">{roomOf(s)}</span>{/if}</span>
						<span class="state"><StatusBadge tone={statusTone[s.status]}>{statusLabel(s.status)}</StatusBadge>{#if s.auto_collected}<span class="t-dense mt-1 block text-[var(--text-muted)]">{autoCollectedText(s)}</span>{/if}</span>
						{#if s.tab_switches > 0}
							<span class="exits t-sm tabular text-[var(--status-warning)]">{s.tab_switches} kali<span class="phone-only">&nbsp;keluar layar</span></span>
						{/if}
						{#if showScores && scoreText(s)}<span class="score t-sm tabular {s.awaiting_correction ? 'text-[var(--text-muted)]' : 'font-semibold'}">{#if !s.ability && (!s.awaiting_correction || formatScore(s.nilai_sementara))}<span class="phone-only font-normal text-[var(--text-muted)]">Nilai&nbsp;</span>{/if}{scoreText(s)}{#if formatScore(s.nilai_sementara)}<span class="t-dense block">Sementara, {s.pending_essay_count} esai belum dinilai</span>{/if}</span>{/if}
					{/snippet}
					<li>
						{#if actionable(s)}
							<button type="button" class="row clickable" disabled={!canAct} onclick={() => (actionsFor = s.id)}>
								{@render cells()}
								<Icon name="chevron-right" size={16} class="chevron text-[var(--text-muted)]" />
								<span class="sr-only">Buka tindakan</span>
							</button>
						{:else}
							<div class="row">{@render cells()}</div>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</section>
{/if}

<Modal open={actionsFor !== null} title="Tindakan untuk siswa" size="sm" onclose={() => (actionsFor = null)}>
	{#if selectedStudent?.is_logged_in && selectedStudent.status !== 'submitted' && canAct}
		{@const target = selectedStudent}
		<p class="t-body font-semibold">{target.nama_peserta}</p>
		<p class="t-sm text-[var(--text-muted)]">{target.no_id}, {target.nama_kelas}{#if makeup && target.nama_mapel}, {target.nama_mapel}{/if}</p>
		<p class="t-sm mt-2 text-[var(--text-secondary)]">{savedAnswersText(target, zone ?? undefined)}</p>
		<div class="mt-4 grid gap-2">
			<Button variant="secondary" onclick={() => openAction(target, 'transfer')}><Icon name="device-move" size={16} />Pindah perangkat</Button>
			<Button variant="secondary" onclick={() => openAction(target, 'reset')}><Icon name="restart" size={16} />Mulai ulang ujian</Button>
		</div>
		<div class="mt-4 grid gap-2 border-t border-[var(--border-default)] pt-4">
			<Button variant="secondary" onclick={() => openAction(target, 'trigger')}><Icon name="send" size={16} />Kumpulkan jawaban sekarang</Button>
			<p class="t-sm mb-2 text-[var(--text-muted)]">Ujian siswa selesai dengan jawaban yang ada di layarnya.</p>
			{#if hasSavedAnswers(target)}
				<Button variant="secondary" onclick={() => openAction(target, 'saved')}><Icon name="server" size={16} />Kumpulkan jawaban yang tersimpan</Button>
				<p class="t-sm mb-2 text-[var(--text-muted)]">Untuk perangkat yang mati dan tidak diganti. Ujian siswa selesai dengan jawaban terakhir di server.</p>
			{/if}
			<Button variant="danger" onclick={() => openAction(target, 'close')}><Icon name="sheet-off" size={16} />Akhiri tanpa jawaban</Button>
			<p class="t-sm text-[var(--text-muted)]">{hasSavedAnswers(target) ? 'Jawaban yang tersimpan di server menunggu keputusan pengawas atau admin.' : 'Jawaban yang belum terkirim bisa hilang.'}</p>
		</div>
	{:else}
		<p>Status siswa berubah atau tidak tersedia. Periksa kembali daftar siswa.</p>
	{/if}
</Modal>

<!-- Force submit / close without answers: the mode is chosen in the actions dialog. -->
<Modal closeOnBackdrop={!actionLoading} open={forceSubmitTarget !== null} onclose={() => (forceSubmitTarget = null)} title={ending[forceSubmitMode].title} size="sm">
	{#if forceSubmitTarget}
		<p class="t-body text-[var(--text-secondary)]">
			<strong class="text-[var(--text-primary)]">{forceSubmitTarget.nama_peserta}</strong> ({forceSubmitTarget.no_id}).
			{#if forceSubmitMode === 'trigger'}
				Perangkat siswa diminta mengirim jawaban. Layar ujiannya harus masih terbuka dan tersambung. Periksa statusnya setelah ini.
			{:else if forceSubmitMode === 'saved'}
				{savedAnswersText(forceSubmitTarget, zone ?? undefined)} Jawaban itu langsung dinilai dan ujian siswa ini selesai. Jika siswa masih mau melanjutkan, pilih Pindah perangkat.
			{:else}
				Ujian diakhiri tanpa menunggu perangkat siswa. {hasSavedAnswers(forceSubmitTarget)
					? 'Jawaban yang tersimpan di server masuk ke daftar jawaban yang menunggu diperiksa.'
					: 'Jawaban yang belum terkirim bisa hilang.'} Pakai hanya jika perangkat tidak bisa dipakai lagi.
			{/if}
		</p>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (forceSubmitTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button variant={forceSubmitMode === 'close' ? 'danger' : 'primary'} loading={actionLoading} onclick={executeForceSubmit}>
			{ending[forceSubmitMode].confirm}
		</Button>
	{/snippet}
</Modal>

<!-- Transfer Device Modal -->
<Modal closeOnBackdrop={!actionLoading} open={transferTarget !== null} onclose={() => (transferTarget = null)} title="Pindah perangkat" size="sm">
	{#if transferTarget}
		<div class="flex flex-col gap-3">
			<p class="t-body text-[var(--text-secondary)]">
				Akses <strong class="text-[var(--text-primary)]">{transferTarget.nama_peserta}</strong> ({transferTarget.no_id}) di perangkat lama akan dicabut. Siswa dapat masuk di perangkat baru tanpa mengulang waktu ujian.
			</p>
			{#if hasSavedAnswers(transferTarget)}
				<p class="t-body text-[var(--text-secondary)]">{savedAnswersText(transferTarget, zone ?? undefined)} Siswa melanjutkan dari sana.</p>
			{:else}
				<p class="t-body rounded-xl bg-[var(--status-warning-soft)] px-4 py-3 text-[var(--status-warning)]" role="alert">Belum ada jawaban siswa ini di server. Di perangkat baru ia mulai dari lembar kosong.</p>
			{/if}
			<p class="t-sm text-[var(--text-muted)]">Jika perangkat lama masih menyala tetapi terputus, sambungkan dulu dan tunggu sebentar agar jawaban terakhirnya ikut.</p>
			<Input
				id="transfer-reason"
				label="Alasan pindah perangkat"
				placeholder="Contoh: komputer siswa mati"
				bind:value={transferReason}
				required
			/>
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => (transferTarget = null)} disabled={actionLoading}>Batal</Button>
		<Button variant="primary" loading={actionLoading} onclick={() => void executeTransferDevice()}>
			Izinkan pindah
		</Button>
	{/snippet}
</Modal>

<!-- Unlock / Reset Confirmation -->
<ConfirmDialog
	open={confirmAction !== null}
	title={confirmAction?.type === 'unlock' ? 'Buka kunci siswa ini?' : 'Mulai ulang ujian siswa ini?'}
	message={confirmAction?.type === 'unlock'
		? `${confirmAction.student.nama_peserta} dapat melanjutkan ujian.`
		: `${confirmAction?.student.nama_peserta ?? ''} (${confirmAction?.student.no_id ?? ''}) harus mengerjakan dari awal. Semua jawaban yang sudah diisi tidak ikut. Jika hanya ganti perangkat, pilih Pindah perangkat agar jawaban dan sisa waktu tetap.`}
	confirmLabel={confirmAction?.type === 'unlock' ? 'Buka kunci' : 'Mulai ulang'}
	variant={confirmAction?.type === 'unlock' ? 'primary' : 'danger'}
	loading={actionLoading}
	onconfirm={executeConfirmAction}
	oncancel={() => (confirmAction = null)}
/>

<style>
	.help { border-color: color-mix(in srgb, var(--status-warning-vivid) 45%, var(--border-default)); overflow: hidden; }
	.help h2 { display: flex; align-items: center; gap: .5rem; padding: .75rem 1.25rem; color: var(--status-warning); background: var(--status-warning-soft); }
	.help h2 span { margin-left: auto; }
	.help li { padding: .75rem 1.25rem; }
	.help li + li { border-top: 1px solid var(--border-default); }

	.progress { padding: 1.125rem 1.25rem; border-bottom: 1px solid var(--border-default); }
	.bar { display: flex; gap: 3px; height: .625rem; }
	.bar span { min-width: .375rem; flex-basis: 0; border-radius: 3px; }
	.bar span:first-child { border-top-left-radius: 9px; border-bottom-left-radius: 9px; }
	.bar span:last-child { border-top-right-radius: 9px; border-bottom-right-radius: 9px; }
	.legend { display: flex; flex-wrap: wrap; gap: .375rem 1.25rem; margin-top: .75rem; font-size: var(--text-sm); color: var(--text-secondary); }
	.legend li { display: flex; align-items: center; gap: .5rem; }
	.legend strong { font-weight: 600; color: var(--text-primary); }
	.key { width: .625rem; height: .625rem; border-radius: 3px; }
	.submitted { background: var(--status-success-vivid); }
	.working { background: var(--accent-vivid); }
	.help.key, .bar .help { border: 0; background: var(--status-warning-vivid); }
	.closed { background: var(--status-danger); }
	.absent { background: var(--border-strong); }
	.filters { display: grid; gap: .625rem; padding: .875rem 1.25rem; }
	.filters > :global(.show-scores) { justify-self: start; }
	.row {
		display: grid;
		width: 100%;
		grid-template-columns: minmax(0, 1fr) auto 1rem;
		grid-template-areas: 'who state chevron' 'class exits chevron' 'class score chevron';
		align-content: center;
		align-items: center;
		column-gap: .75rem;
		min-height: 3.75rem;
		padding: .625rem 1.25rem;
		text-align: left;
	}
	.clickable:disabled { opacity: .6; }
	.clickable:focus-visible { outline-offset: -2px; }
	@media (hover: hover) {
		.clickable:not(:disabled):hover { background: var(--bg-subtle); }
	}
	.who { grid-area: who; min-width: 0; display: flex; align-items: center; gap: .75rem; }
	.chip { display: inline-block; margin-right: .5rem; padding: .0625rem .5rem; border-radius: .375rem; font-weight: 500; }
	.class { grid-area: class; min-width: 0; align-self: start; padding-left: 3rem; }
	.state { grid-area: state; justify-self: end; text-align: right; }
	.exits { grid-area: exits; justify-self: end; }
	.score { grid-area: score; justify-self: end; max-width: 8.5rem; text-align: right; }
	.row :global(.chevron) { grid-area: chevron; }
	.head { display: none; }
	@media (min-width: 48rem) {
		.filters { grid-template-columns: minmax(0, 1fr) minmax(12rem, 16rem); align-items: center; }
		.filters > :first-child { order: 1; }
		.filters:has(> :global(.show-scores)) { grid-template-columns: minmax(0, 1fr) minmax(9rem, 14rem) auto; }
		.filters > :global(.show-scores) { order: 2; }
		.row {
			grid-template-columns: minmax(0, 2.2fr) minmax(0, 1fr) minmax(0, 1.3fr) 5.5rem 8rem 1rem;
			grid-template-areas: 'who class state exits score chevron';
		}
		.head { display: grid; min-height: 2.25rem; padding-block: 0; border-top: 1px solid var(--border-default); background: var(--bg-canvas); }
		.class { align-self: center; padding-left: 0; }
		.state, .exits, .score { justify-self: start; text-align: left; }
		.score { justify-self: end; text-align: right; }
		.phone-only { display: none; }
	}
</style>
