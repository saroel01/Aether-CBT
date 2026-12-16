<script module lang="ts">
	export type LoginPortalRole = 'student' | 'teacher' | 'supervisor' | 'admin';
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
	import type { SegmentOption } from '#lib/components/ui/SegmentedControl.svelte';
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
		{ value: 'teacher', label: 'Guru' },
		{ value: 'supervisor', label: 'Ruang' },
		{ value: 'admin', label: 'Admin' }
	];

	const headingText = $derived(
		activeRole === 'student'
			? 'Masuk ruang ujian'
			: activeRole === 'supervisor'
				? 'Masuk dengan akun ruang'
				: activeRole === 'teacher' ? 'Masuk sebagai guru' : 'Masuk sebagai admin'
	);

	function handleRoleSwitch(next: LoginPortalRole): void {
		activeRole = next;
		supUsername = supPassword = '';
		errorMsg = '';
		showPassword = false;
		if (typeof window !== 'undefined') {
			const targetPath =
				next === 'student' ? '/student/login' : next === 'teacher' ? '/teacher/login' : next === 'supervisor' ? '/supervisor/login' : '/admin';
			const currentPath = window.location.pathname;
			if (
				(currentPath === '/' ||
					currentPath === '/student/login' ||
					currentPath === '/supervisor/login' || currentPath === '/teacher/login' ||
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
			await goto('/student/select-subject');
		} catch (err: unknown) {
			errorMsg = getErrorMessage(err, 'Nomor peserta, kata sandi, atau token ujian tidak valid.', 'student_login');
		} finally {
			loading = false;
		}
	}

	async function submitSupervisor(): Promise<void> {
		if (!supUsername.trim() || !supPassword) {
			errorMsg = 'Nama pengguna dan kata sandi wajib diisi.';
			return;
		}
		loading = true;
		errorMsg = '';
		try {
			if (activeRole === 'teacher') {
				const res = await apiRequest<AdminLoginData>('/auth/teacher-login', {
					method: 'POST', raw401: true,
					body: { username: supUsername.trim(), password: supPassword }
				});
				authState.setSession(res.data.token, res.data.user);
				await goto('/teacher');
				return;
			}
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
		if (loading) return;
		if (activeRole === 'student') await submitStudent();
		else if (activeRole === 'supervisor' || activeRole === 'teacher') await submitSupervisor();
		else await submitAdmin();
	}

	onMount(() => {
		const params = new URLSearchParams(window.location.search);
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
	<div class="panel">
		<div class="art">
			<AetherStageCanvas />
			<a class="relative inline-flex" href="/"><BrandMark /></a>
		</div>
		<div class="portal-body">
			<header class="flex items-center justify-between gap-2">
				<a class="wordmark" href="/"><BrandMark size="sm" /></a>
				<ThemeToggle iconOnly />
			</header>
			<div class="my-auto py-6">
				<h1 class="t-section">{headingText}</h1>
				<fieldset class="mt-field grid grid-cols-4 border-b border-[var(--border-default)]" disabled={loading}>
					<legend class="sr-only">Pilih peran masuk</legend>
					{#each roleOptions as role}
						<label class="cursor-pointer">
							<input type="radio" name="role" class="peer sr-only" checked={activeRole === role.value} onchange={() => handleRoleSwitch(role.value)} />
							<span class="t-sm block border-b-2 border-transparent min-h-11 py-compact text-center font-medium text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] peer-checked:border-[var(--accent)] peer-checked:text-[var(--accent)] peer-focus-visible:outline-2 peer-focus-visible:outline-[var(--accent)]">
								{role.label}
							</span>
						</label>
					{/each}
				</fieldset>
				{#if errorMsg}
					<div
						role="alert"
						class="mt-field flex items-start gap-related rounded-xl border border-[var(--status-danger)]/35 bg-[var(--status-danger-soft)] px-field py-compact text-[var(--status-danger)]"
					>
						<Icon name="alert" size={16} class="mt-0.5 shrink-0" />
						<p class="t-sm">{errorMsg}</p>
					</div>
				{/if}

				<form onsubmit={handleSubmit} class="mt-group flex flex-col [--field-label-gap:var(--spacing-label)]" aria-busy={loading}>
					{#if activeRole === 'student'}
						<Input
							label="Nomor peserta"
							bind:value={studentNoId}
							placeholder="Contoh: 2024001"
							autocomplete="username"
							required
						/>

						<div class="mt-field flex flex-col gap-label">
							<label for="portal-student-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
							<div class="relative">
								<input
									id="portal-student-pw"
									type={showPassword ? 'text' : 'password'}
									bind:value={studentPassword}
									placeholder="Masukkan kata sandi"
									autocomplete="current-password"
									required
									class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-12 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
								/>
								<button
									type="button"
									onclick={() => (showPassword = !showPassword)}
									aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
									class="ui-transition absolute top-1/2 right-1 inline-flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
								>
									<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
								</button>
							</div>
						</div>

						<div class="mt-field flex flex-col gap-label">
							<label for="portal-student-token" class="t-sm font-medium text-[var(--text-secondary)]">Token ujian</label>
							<input
								id="portal-student-token"
								aria-describedby="portal-student-token-note"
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

						<p id="portal-student-token-note" class="t-sm mt-related text-[var(--text-secondary)]">
							Gunakan token dari pengawas ruang.
						</p>

						<div class="mt-group">
							<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
								<span>Masuk ujian</span>
								<Icon name="arrow-right" size={17} />
							</Button>
						</div>
					{:else if activeRole === 'supervisor' || activeRole === 'teacher'}
						<Input
							label={activeRole === 'teacher' ? 'Nama pengguna guru' : 'Nama pengguna ruang'}
							bind:value={supUsername}
							placeholder={activeRole === 'teacher' ? 'Nama pengguna' : 'Contoh: ruang_a'}
							autocomplete="username"
							required
						/>

						<div class="mt-field flex flex-col gap-label">
							<label for="portal-sup-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
							<div class="relative">
								<input
									id="portal-sup-pw"
									type={showPassword ? 'text' : 'password'}
									bind:value={supPassword}
									placeholder="Masukkan kata sandi"
									autocomplete="current-password"
									required
									class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-12 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
								/>
								<button
									type="button"
									onclick={() => (showPassword = !showPassword)}
									aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
									class="ui-transition absolute top-1/2 right-1 inline-flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
								>
									<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
								</button>
							</div>
						</div>

						<div class="mt-group">
							<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
								<span>{activeRole === 'teacher' ? 'Masuk sebagai guru' : 'Buka ruang pantau'}</span>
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

						<div class="mt-field flex flex-col gap-label">
							<label for="portal-admin-pw" class="t-sm font-medium text-[var(--text-secondary)]">Kata sandi</label>
							<div class="relative">
								<input
									id="portal-admin-pw"
									type={showPassword ? 'text' : 'password'}
									bind:value={adminPassword}
									placeholder="Masukkan kata sandi"
									autocomplete="current-password"
									required
									class="ui-transition t-body h-11 w-full rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] pr-12 pl-3.5 text-[var(--text-primary)] placeholder:text-[var(--text-muted)] hover:border-[var(--border-strong)] focus:border-[var(--accent)]"
								/>
								<button
									type="button"
									onclick={() => (showPassword = !showPassword)}
									aria-label={showPassword ? 'Sembunyikan kata sandi' : 'Tampilkan kata sandi'}
									class="ui-transition absolute top-1/2 right-1 inline-flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-muted)] hover:bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
								>
									<Icon name={showPassword ? 'eye-off' : 'eye'} size={16} />
								</button>
							</div>
						</div>

						<div class="mt-group">
							<Button type="submit" variant="primary" size="lg" fullWidth {loading}>
								<span>Masuk dasbor</span>
								<Icon name="arrow-right" size={17} />
							</Button>
						</div>
					{/if}
				</form>
			</div>
		</div>
	</div>
</main>

<style>
	.portal { display: grid; place-items: center; min-height: 100dvh; padding: clamp(1rem, 4vw, 3rem); }
	.panel {
		display: grid;
		grid-template-columns: 46% minmax(0, 1fr);
		background: var(--bg-surface);
		width: min(100%, 61rem);
		border-radius: 1.25rem;
		border: 1px solid var(--border-default);
		box-shadow: var(--shadow-card);
		overflow: hidden;
	}
	.art { position: relative; padding: 2.25rem; --text-primary: white; --accent: #a9ecdc; --accent-fg: #103755; }
	.portal-body { display: flex; flex-direction: column; min-height: 38rem; padding: 1.5rem clamp(2rem, 5vw, 4rem); overflow-wrap: anywhere; }
	.portal-body :global(input) { font-size: 1rem; border-radius: .5rem; }
	.wordmark { display: none; }
	@media (min-width: 51.01rem) { header { justify-content: flex-end; } }
	@media (max-width: 51rem) {
		.panel { max-width: 28rem; grid-template-columns: minmax(0, 1fr); }
		.art { padding: 0; height: min(55vw, 15rem); }
		.art a { display: none; }
		.wordmark { display: inline-flex; }
		.portal-body { min-height: 0; padding: 1rem 1.5rem .25rem; }
	}
	@media (max-width: 32rem) {
		.portal { display: block; background: var(--bg-surface); padding: 0; }
		.panel { border: none; border-radius: 0; box-shadow: none; max-width: 100%; }
		.portal-body { padding-inline: var(--spacing-field); }
	}
	@media (max-width: 51rem) and (max-height: 44rem) {
		.art { display: none; }
	}
</style>
