<script module lang="ts">
	export type LoginPortalRole = 'student' | 'supervisor' | 'admin';
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { AdminLoginData, StudentLoginData, SupervisorLoginData } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import AetherStageCanvas from './AetherStageCanvas.svelte';
	import BrandMark from '#lib/components/ui/BrandMark.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import SegmentedControl, { type SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
	import ThemeToggle from '#lib/components/ui/ThemeToggle.svelte';

	interface Props {
		initialRole?: LoginPortalRole;
		onAdminSuccess?: () => void;
	}

	let { initialRole = 'student', onAdminSuccess }: Props = $props();

	let activeRole = $state<LoginPortalRole>('student');
	$effect.pre(() => {
		activeRole = initialRole;
	});

	// Student form
	let studentNoId = $state('');
	let studentPassword = $state('');
	let studentToken = $state('');

	// Supervisor form
	let supUsername = $state('');
	let supPassword = $state('');

	// Admin form
	let adminUsername = $state('');
	let adminPassword = $state('');

	let showPassword = $state(false);
	let loading = $state(false);
	let errorMsg = $state('');

	const roleOptions: ReadonlyArray<SegmentOption<LoginPortalRole>> = [
		{ value: 'student', label: 'Peserta' },
		{ value: 'supervisor', label: 'Pengawas' },
		{ value: 'admin', label: 'Admin' }
	];

	const headingText = $derived(
		activeRole === 'student'
			? 'Masuk ruang ujian'
			: activeRole === 'supervisor'
				? 'Masuk pengawas ruang'
				: 'Masuk administrator'
	);

	function handleRoleSwitch(next: LoginPortalRole): void {
		activeRole = next;
		errorMsg = '';
		showPassword = false;
		if (typeof window !== 'undefined') {
			const targetPath =
				next === 'student' ? '/student/login' : next === 'supervisor' ? '/supervisor/login' : '/admin';
			const currentPath = window.location.pathname;
			if (
				(currentPath === '/' ||
					currentPath === '/student/login' ||
					currentPath === '/supervisor/login' ||
					currentPath === '/admin') &&
				currentPath !== targetPath
			) {
				window.history.replaceState(window.history.state, '', targetPath);
			}
		}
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
		if (!cleanNoId || !studentPassword || !cleanToken) {
			errorMsg = 'Nomor peserta, kata sandi, dan token wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			const res = await apiRequest<StudentLoginData>('/auth/student-login', {
				method: 'POST',
				raw401: true,
				body: { no_id: cleanNoId, password: studentPassword, token: cleanToken }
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
				cleanToken
			);
			toastState.success('Berhasil masuk. Memuat daftar sesi ujian.');
			await goto('/student/select-subject');
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Nomor peserta, kata sandi, atau token ujian tidak valid.', 'student_login');
		} finally {
			loading = false;
		}
	}

	async function submitSupervisor(): Promise<void> {
		if (!supUsername.trim() || !supPassword) {
			errorMsg = 'Username dan kata sandi ruang wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			const res = await apiRequest<SupervisorLoginData>('/auth/supervisor-login', {
				method: 'POST',
				raw401: true,
				body: { username: supUsername.trim(), password: supPassword }
			});
			authState.setSession(res.data.token, {
				id: res.data.ruang_id,
				tenant_id: authState.tenantId,
				role: 'supervisor',
				username: supUsername.trim(),
				ruang_id: res.data.ruang_id,
				room_name: res.data.room_name
			});
			toastState.success(`Masuk sebagai pengawas ${res.data.room_name}.`);
			await goto('/supervisor');
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Nama pengguna atau kata sandi pengawas salah.', 'staff_login');
		} finally {
			loading = false;
		}
	}

	async function submitAdmin(): Promise<void> {
		if (!adminUsername.trim() || !adminPassword) {
			errorMsg = 'Nama pengguna dan kata sandi wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			const res = await apiRequest<AdminLoginData>('/auth/login', {
				method: 'POST',
				raw401: true,
				body: { username: adminUsername.trim(), password: adminPassword }
			});
			authState.setSession(res.data.token, {
				id: res.data.user.id,
				tenant_id: res.data.user.tenant_id,
				username: res.data.user.username,
				full_name: res.data.user.full_name,
				role: res.data.user.role
			});
			toastState.success(`Selamat datang, ${res.data.user.full_name || res.data.user.username}.`);
			if (onAdminSuccess) {
				onAdminSuccess();
			} else {
				await goto('/admin');
			}
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Nama pengguna atau kata sandi administrator salah.', 'staff_login');
		} finally {
			loading = false;
		}
	}

	async function handleSubmit(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (activeRole === 'student') await submitStudent();
		else if (activeRole === 'supervisor') await submitSupervisor();
		else await submitAdmin();
	}

	onMount(() => {
		const params = new URLSearchParams(window.location.search);
		const qToken = params.get('token');
		const qNoId = params.get('no_id');
		const qPass = params.get('password');

		if (qToken || qNoId || qPass) {
			activeRole = 'student';
			if (qToken) studentToken = qToken.toUpperCase();
			if (qNoId) studentNoId = qNoId;
			if (qPass) studentPassword = qPass;

			if (qToken && qNoId && qPass) {
				void submitStudent();
			} else {
				toastState.info('Data kartu QR telah diisi otomatis.');
			}
		}
	});
</script>

<div class="relative flex min-h-dvh flex-col text-[var(--text-primary)]">
	<AetherStageCanvas />

	<!-- Borderless single-line top bar bleeding to y=0 -->
	<header class="relative z-20">
		<div class="mx-auto flex h-16 max-w-6xl items-center justify-between gap-4 px-5 sm:px-8">
			<a href="/" class="no-underline">
				<BrandMark />
			</a>
			<ThemeToggle iconOnly />
		</div>
	</header>

	<!-- Login-first focal centerpiece -->
	<main class="relative z-10 mx-auto flex w-full max-w-[440px] flex-1 flex-col justify-center px-5 py-10">
		<div
			class="rounded-2xl border border-[var(--border-default)] bg-[var(--bg-glass)] p-6 shadow-[var(--shadow-elevated)] backdrop-blur-xl sm:p-8"
		>
			<div class="flex flex-col items-center text-center">
				<h1 class="font-display text-[28px] leading-tight font-extrabold tracking-[-0.03em] text-[var(--text-primary)]">
					{headingText}
				</h1>
				<div class="mt-5">
					<SegmentedControl
						options={roleOptions}
						value={activeRole}
						onchange={handleRoleSwitch}
						ariaLabel="Pilih peran masuk"
					/>
				</div>
			</div>

			{#if errorMsg}
				<div
					role="alert"
					class="mt-5 flex items-start gap-2.5 rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] px-3.5 py-3 text-[var(--status-danger)]"
				>
					<Icon name="alert" size={16} class="mt-0.5 shrink-0" />
					<p class="t-sm">{errorMsg}</p>
				</div>
			{/if}

			<form onsubmit={handleSubmit} class="mt-6 flex flex-col gap-4">
				{#if activeRole === 'student'}
					<Input
						label="Nomor peserta"
						bind:value={studentNoId}
						placeholder="Contoh: 2024001"
						autocomplete="username"
						required
					/>

					<div class="flex flex-col gap-1.5">
						<label for="portal-student-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
						<div class="relative">
							<input
								id="portal-student-pw"
								type={showPassword ? 'text' : 'password'}
								bind:value={studentPassword}
								placeholder="Masukkan kata sandi"
								autocomplete="current-password"
								required
								class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-10 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
							/>
							<button
								type="button"
								onclick={() => (showPassword = !showPassword)}
								aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
								class="ui-transition absolute top-1/2 right-2.5 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
							>
								<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
							</button>
						</div>
					</div>

					<div class="flex flex-col gap-1.5">
						<label for="portal-student-token" class="t-sm font-medium text-[var(--text-secondary)]">Token ujian</label>
						<input
							id="portal-student-token"
							type="text"
							value={studentToken}
							oninput={handleStudentTokenInput}
							maxlength={32}
							placeholder="Contoh: K7M4P9"
							autocomplete="off"
							required
							class="ui-transition t-body tabular h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] px-3.5 font-semibold tracking-[0.2em] text-[var(--text-primary)] uppercase placeholder:font-normal placeholder:tracking-normal placeholder:normal-case placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
						/>
					</div>

					<p class="t-sm text-[var(--text-secondary)]">
						Nomor peserta dan kata sandi ada di kartu ujian; token ujian ada di papan pengawas.
					</p>

					<div class="pt-1">
						<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
							<span>Masuk ujian</span>
							<Icon name="arrow-right" size={17} />
						</Button>
					</div>
				{:else if activeRole === 'supervisor'}
					<Input
						label="Username ruang"
						bind:value={supUsername}
						placeholder="Contoh: ruang_a"
						autocomplete="username"
						required
					/>

					<div class="flex flex-col gap-1.5">
						<label for="portal-sup-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
						<div class="relative">
							<input
								id="portal-sup-pw"
								type={showPassword ? 'text' : 'password'}
								bind:value={supPassword}
								placeholder="Masukkan kata sandi ruang"
								autocomplete="current-password"
								required
								class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-10 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
							/>
							<button
								type="button"
								onclick={() => (showPassword = !showPassword)}
								aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
								class="ui-transition absolute top-1/2 right-2.5 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
							>
								<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
							</button>
						</div>
					</div>

					<div class="pt-2">
						<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
							<span>Buka ruang pantau</span>
							<Icon name="arrow-right" size={17} />
						</Button>
					</div>
				{:else}
					<Input
						label="Nama pengguna"
						bind:value={adminUsername}
						placeholder="admin"
						autocomplete="username"
						required
					/>

					<div class="flex flex-col gap-1.5">
						<label for="portal-admin-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
						<div class="relative">
							<input
								id="portal-admin-pw"
								type={showPassword ? 'text' : 'password'}
								bind:value={adminPassword}
								placeholder="Masukkan kata sandi"
								autocomplete="current-password"
								required
								class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-10 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
							/>
							<button
								type="button"
								onclick={() => (showPassword = !showPassword)}
								aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
								class="ui-transition absolute top-1/2 right-2.5 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
							>
								<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
							</button>
						</div>
					</div>

					<div class="pt-2">
						<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
							<span>Masuk dasbor</span>
							<Icon name="arrow-right" size={17} />
						</Button>
					</div>
				{/if}
			</form>
		</div>
	</main>
</div>
