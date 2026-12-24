<script lang="ts">
	import { onMount } from 'svelte';
	import { goto, replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { portalPaths, teacherReturn, teacherResumeWithFilters, type LoginPortalRole, type TeacherAnalysisFilters } from '#lib/utils/portal.js';
	import { apiRequest } from '#lib/api/client.js';
	import { authState, type StoredAttempt } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import { isSupersededExamLease } from '#lib/exam/pendingSubmission.js';
	import { readStudentReceipt } from '#lib/exam/studentReceipt.js';
	import { unsentExam } from '#lib/exam/unsentExam.js';
	import type { RemainingTimeData, StaffLoginData, StudentLoginData } from '#lib/types/api.js';
	import { ApiError, getErrorMessage } from '#lib/utils/errors.js';
	import AnswerSheetArt from '#lib/components/ui/AnswerSheetArt.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	interface Props {
		initialRole?: LoginPortalRole;
	}

	let { initialRole = 'student' }: Props = $props();

	let activeRole = $state<LoginPortalRole>('student');
	$effect.pre(() => {
		activeRole = initialRole;
	});

	// Student form
	let studentNoId = $state('');
	let password = $state('');
	let studentToken = $state('');

	let username = $state('');
	let showPassword = $state(false);
	let loading = $state(false);
	let errorMsg = $state('');

	// The schedule closed while this device was off. Nobody can sign in to that exam any more,
	// but the answers are here and the server still takes them.
	let leftover = $state('');
	async function findLeftover(): Promise<void> {
		const attempt = authState.attempt;
		if (!attempt || !authState.isAuthenticated || authState.role !== 'student' || authState.user?.id !== attempt.pesertaId) return;
		if (!unsentExam(authState.tenantId, attempt)) return;
		try {
			const query = new URLSearchParams({ session_id: String(attempt.sessionId), attempt_token: attempt.attemptToken, device_id: authState.getDeviceId() });
			const { data } = await apiRequest<RemainingTimeData>(`/student/remaining-time?${query}`, { raw401: true });
			if (data.force_submit && data.remaining_seconds <= 0) leftover = attempt.examLabel || 'ujian terakhir';
		} catch (err: unknown) {
			// Moved to another device, closed, or no connection: nothing to offer here. Unless the
			// server handed in the copy it had, because this device may know more.
			if (isSupersededExamLease(err) && await copyHandedIn(attempt)) leftover = attempt.examLabel || 'ujian terakhir';
		}
	}

	async function copyHandedIn({ sessionId, attemptToken }: StoredAttempt): Promise<boolean> {
		try {
			const query = new URLSearchParams({ session_id: String(sessionId), attempt_token: attemptToken });
			return readStudentReceipt((await apiRequest<unknown>(`/student/submission-status?${query}`, { raw401: true })).data)?.savedCopy ?? false;
		} catch {
			return false;
		}
	}

	const staffRoles = [
		{ value: 'teacher', label: 'Guru' },
		{ value: 'admin', label: 'Admin' }
	] as const;

	const headingText = $derived(
		activeRole === 'student'
			? 'Masuk ujian'
			: activeRole === 'results' ? 'Lihat hasil tryout'
			: activeRole === 'teacher' ? 'Masuk sebagai guru' : 'Masuk sebagai admin'
	);

	function handleRoleSwitch(next: LoginPortalRole): void {
		activeRole = next;
		username = password = '';
		errorMsg = '';
		showPassword = false;
		replaceState(portalPaths[next], page.state);
	}

	// A real link, so it can still be opened in a new tab.
	function handlePortalLink(e: MouseEvent, next: LoginPortalRole): void {
		if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
		e.preventDefault();
		if (!loading) handleRoleSwitch(next);
	}

	function handleStudentTokenInput(e: Event): void {
		const el = e.currentTarget as HTMLInputElement;
		const cleaned = el.value.toUpperCase().replace(/[^A-Z0-9]/g, '');
		studentToken = cleaned;
		if (el.value !== cleaned) el.value = cleaned;
	}

	async function submitStudent(): Promise<void> {
		const cleanNoId = studentNoId.trim();
		const cleanToken = studentToken.trim();
		const results = activeRole === 'results';
		if (!cleanNoId || !password || (!cleanToken && !results)) {
			errorMsg = results ? 'Nomor peserta dan kata sandi wajib diisi.' : 'Nomor peserta, kata sandi, dan token wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			const res = await apiRequest<StudentLoginData>(results ? '/auth/student-results-login' : '/auth/student-login', {
				method: 'POST',
				raw401: true,
				body: { no_id: cleanNoId, password, ...(results ? {} : { token: cleanToken }) }
			});
			const data = res.data;
			const pesertaId = data.peserta_id ?? data.user?.id ?? 0;
			const tenantId = data.tenant_id ?? data.user?.tenant_id ?? 1;
			authState.setSession(
				data.token,
				{
					id: pesertaId,
					tenant_id: tenantId,
					role: 'student',
					no_id: data.no_id ?? data.user?.no_id ?? cleanNoId,
					nama_peserta: data.nama_peserta ?? data.user?.nama_peserta ?? cleanNoId,
					kelas_id: data.kelas_id ?? data.user?.kelas_id ?? 0,
					ruang_id: data.ruang_id ?? data.user?.ruang_id ?? 0
				},
				cleanToken,
				data.session_id
			);
			// The result page takes over by itself once a student is signed in.
			if (!results) await goto('/student/select-subject');
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, results ? 'Nomor peserta atau kata sandi tidak sesuai.' : 'Nomor peserta, kata sandi, atau token ujian tidak valid.', 'student_login');
		} finally {
			loading = false;
		}
	}

	async function submitStaff(role: 'admin' | 'teacher'): Promise<void> {
		if (!username.trim() || !password) {
			errorMsg = 'Nama pengguna dan kata sandi wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			const endpoint = role === 'teacher' ? '/auth/teacher-login' : '/auth/login';
			const { data } = await apiRequest<StaffLoginData>(endpoint, {
				method: 'POST',
				raw401: true,
				body: { username: username.trim(), password }
			});
			const { id, tenant_id, username: name, full_name, role: userRole } = data.user;
			authState.setSession(data.token, { id, tenant_id, username: name, full_name, role: userRole });
			if (role === 'admin') toastState.success(`Selamat datang, ${full_name || name}.`);
			if (role !== 'teacher') {
				await goto('/admin');
				return;
			}
			const requested = teacherReturn(page.url.searchParams.get('kembali'));
			let destination = requested?.href ?? '/teacher';
			if (requested?.href.startsWith('/teacher?tab=analisis&')) {
				try {
					const { data } = await apiRequest<TeacherAnalysisFilters>('/teacher/teaching/analysis-filters', { raw401: true });
					let ownsUntestedPackage = false;
					if (requested.packageId && !data.packages.some(p => p.id === requested.packageId)) {
						try {
							await apiRequest('/teacher/teaching/packages/' + requested.packageId + '/blueprint', { raw401: true });
							ownsUntestedPackage = true;
						} catch (err) {
							// A 422 confirms an in-scope package whose question list is unreadable.
							ownsUntestedPackage = err instanceof ApiError && err.status === 422;
						}
					}
					destination = teacherResumeWithFilters(requested.href, data, ownsUntestedPackage);
				} catch {
					destination = '/teacher?tab=mengajar';
				}
			}
			await goto(destination, { replaceState: true });
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Nama pengguna atau kata sandi salah.', 'staff_login');
		} finally {
			loading = false;
		}
	}

	async function handleSubmit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (loading) return;
		if (activeRole === 'student' || activeRole === 'results') await submitStudent();
		else await submitStaff(activeRole);
	}

	onMount(() => {
		const params = new URLSearchParams(window.location.search);
		if (initialRole === 'student') void findLeftover();
		const qToken = params.get('token');
		const qNoId = params.get('no_id');

		if (qToken || qNoId) {
			activeRole = 'student';
			if (qToken) studentToken = qToken.toUpperCase();
			if (qNoId) studentNoId = qNoId;
		}
	});
</script>

<main class="portal">
	<div class="cover">
		<a class="brand" href="/"><BrandMark onNight /></a>
		<div class="sheet"><AnswerSheetArt /></div>
	</div>

	<div class="side">
	<div class="theme"><ThemeToggle iconOnly /></div>
	<div class="form [overflow-wrap:anywhere]">
		<h1 class="t-section">{headingText}</h1>

		{#if activeRole === 'results'}
			<p class="t-body mt-2 text-[var(--text-secondary)]">Pakai nomor peserta dan kata sandi yang sama dengan ujian. Token tidak diperlukan.</p>
		{:else if activeRole !== 'student'}
			<fieldset class="mt-5 grid grid-cols-2 gap-1 rounded-xl bg-[var(--bg-subtle)] p-1" disabled={loading}>
				<legend class="sr-only">Pilih peran masuk</legend>
				{#each staffRoles as role (role.value)}
					<label class="cursor-pointer">
						<input type="radio" name="role" class="peer sr-only" checked={activeRole === role.value} onchange={() => handleRoleSwitch(role.value)} />
						<span class="ui-transition t-body flex min-h-11 items-center justify-center rounded-lg font-medium text-[var(--text-muted)] hover:text-[var(--text-primary)] peer-checked:bg-[var(--bg-surface)] peer-checked:text-[var(--text-primary)] peer-checked:ring-1 peer-checked:ring-[var(--border-strong)] peer-focus-visible:outline-2 peer-focus-visible:outline-[var(--accent)]">
							{role.label}
						</span>
					</label>
				{/each}
			</fieldset>
		{/if}

		{#if leftover && activeRole === 'student'}
			<div role="status" class="mt-5 rounded-xl bg-[var(--status-warning-soft)] px-field py-compact">
				<p class="t-body text-[var(--status-warning)]">Jawaban <strong class="font-semibold">{authState.user?.nama_peserta ?? authState.user?.no_id}</strong> untuk {leftover} masih ada di perangkat ini dan belum terkirim.</p>
				<div class="mt-3"><Button onclick={() => goto('/student/exam')}>Kirim jawaban</Button></div>
			</div>
		{/if}

		{#if errorMsg}
			<div role="alert" class="mt-5 flex items-start gap-related rounded-xl bg-[var(--status-danger-soft)] px-field py-compact text-[var(--status-danger)]">
				<Icon name="alert" size={18} class="mt-0.5 shrink-0" />
				<p class="t-body">{errorMsg}</p>
			</div>
		{/if}

		<form onsubmit={handleSubmit} class="mt-6 flex flex-col gap-field [--field-label-gap:var(--spacing-label)]" aria-busy={loading}>
			{#if activeRole === 'student' || activeRole === 'results'}
				<Input label="Nomor peserta" bind:value={studentNoId} autocomplete="username" autocapitalize="off" spellcheck={false} enterkeyhint="next" required />
			{:else}
				<Input label="Nama pengguna" bind:value={username} autocomplete="username" autocapitalize="off" spellcheck={false} enterkeyhint="next" required />
			{/if}

			<div class="flex flex-col gap-label">
				<label for="portal-password" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
				<div class="relative">
					<input
						id="portal-password"
						type={showPassword ? 'text' : 'password'}
						bind:value={password}
						autocomplete="current-password"
						autocapitalize="off"
						spellcheck="false"
						enterkeyhint={activeRole === 'student' ? 'next' : 'go'}
						required
						class="ui-transition t-body h-11 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] pr-12 pl-3.5 text-[var(--text-primary)] hover:border-[var(--text-secondary)] focus:border-[var(--accent)]"
					/>
					<button
						type="button"
						onclick={() => (showPassword = !showPassword)}
						aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
						class="ui-transition absolute top-1/2 right-0 inline-flex h-11 w-11 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:text-[var(--text-primary)]"
					>
						<Icon name={showPassword ? 'eye-off' : 'eye'} size={18} />
					</button>
				</div>
			</div>

			{#if activeRole === 'student'}
				<div class="flex flex-col gap-label">
					<label for="portal-student-token" class="t-sm font-medium text-[var(--text-secondary)]">Token ujian</label>
					<input
						id="portal-student-token"
						type="text"
						value={studentToken}
						oninput={handleStudentTokenInput}
						maxlength={32}
						autocomplete="off"
						autocapitalize="characters"
						spellcheck="false"
						enterkeyhint="go"
						required
						class="ui-transition tabular h-12 w-full rounded-lg border border-[var(--border-control)] bg-[var(--bg-surface)] px-3.5 !text-xl font-semibold tracking-[0.28em] text-[var(--text-primary)] uppercase hover:border-[var(--text-secondary)] focus:border-[var(--accent)]"
					/>
				</div>
			{/if}

			<div class="mt-2">
				<Button type="submit" variant="primary" size="lg" fullWidth {loading}>{activeRole === 'results' ? 'Lihat hasil' : 'Masuk'}</Button>
			</div>
		</form>

		<p class="mt-4 flex flex-col items-center">
			{#if activeRole === 'results'}
				<a href="/student/login" class="t-sm inline-flex min-h-11 items-center font-medium text-[var(--accent)] underline">Masuk ujian dengan token</a>
			{:else}
			{#if activeRole === 'student'}
				<a href="/student/results" class="t-sm inline-flex min-h-11 items-center font-medium text-[var(--accent)] underline">Lihat hasil tryout</a>
			{/if}
			<a
				href={portalPaths[activeRole === 'student' ? 'teacher' : 'student']}
				onclick={(e) => handlePortalLink(e, activeRole === 'student' ? 'teacher' : 'student')}
				aria-disabled={loading}
				class="t-sm inline-flex min-h-11 items-center font-medium text-[var(--accent)] underline"
			>
				{activeRole === 'student' ? 'Masuk sebagai guru atau admin' : 'Masuk sebagai siswa'}
			</a>
			{/if}
		</p>
	</div>
	</div>
</main>

<style>
	.portal { display: flex; flex-direction: column; min-height: 100dvh; background: var(--night); }
	.cover { position: relative; flex-shrink: 0; height: clamp(9rem, 24dvh, 13rem); overflow: hidden; background: radial-gradient(120% 90% at 15% 0%, #2A4482 0%, transparent 60%), var(--night); }
	.brand { position: absolute; z-index: 1; left: 1.25rem; top: max(1.25rem, env(safe-area-inset-top)); display: inline-flex; border-radius: .6rem; }
	.sheet { position: absolute; left: 50%; top: 3rem; width: 38rem; transform: translateX(-50%) rotate(-6deg); mask-image: linear-gradient(transparent 1.5rem, #000 4rem); }
	.side { position: relative; flex: 1; display: flex; flex-direction: column; margin-top: -1.25rem; border-radius: 1.25rem 1.25rem 0 0; padding: 1.75rem 1.25rem max(1.5rem, env(safe-area-inset-bottom)); background: var(--bg-surface); }
	.theme { position: absolute; right: 1rem; top: 1.25rem; }
	.form { width: 100%; max-width: 23rem; margin-inline: auto; }
	.form > h1 { min-height: 2.75rem; display: flex; align-items: center; padding-right: 9.5rem; }
	@media (min-width: 60rem) {
		.portal { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(28rem, 1fr); }
		.cover { height: auto; }
		.brand { left: 3rem; top: 2.75rem; }
		.sheet { left: 54%; top: 54%; width: max(100%, 46rem); transform: translate(-50%, -50%) rotate(-8deg); mask-image: linear-gradient(transparent 14%, #000 34%, #000 78%, transparent); }
		.side { margin: 0; border-radius: 0; padding: 2rem; justify-content: center; }
		.theme { right: 2rem; top: 2rem; }
		.form > h1 { min-height: 0; padding: 0; }
	}
</style>
