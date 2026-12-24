<script lang="ts">
	import LoadIssue from '#lib/components/admin/LoadIssue.svelte';
	import PageWindow from '#lib/components/admin/PageWindow.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiRequest } from '#lib/api/client.js';
	import { authState } from '#lib/stores/auth.svelte.js';
	import { toastState } from '#lib/stores/toast.svelte.js';
	import type { Tenant } from '#lib/types/api.js';
	import { getErrorMessage } from '#lib/utils/errors.js';
	import Button from '#lib/components/ui/Button.svelte';
	import EmptyState from '#lib/components/ui/EmptyState.svelte';
	import Icon from '#lib/components/ui/Icon.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Modal from '#lib/components/ui/Modal.svelte';
	import PasswordField from '#lib/components/ui/PasswordField.svelte';
	import Spinner from '#lib/components/ui/Spinner.svelte';
	import StatusBadge from '#lib/components/ui/StatusBadge.svelte';

	let loading = $state(true);
	let loadError = $state('');
	let tenants = $state<Tenant[]>([]);
	let name = $state('');
	let slug = $state('');
	let creating = $state(false);

	let adminTarget = $state<Tenant | null>(null);
	let adminUsername = $state('');
	let adminFullName = $state('');
	let adminPassword = $state('');
	let creatingAdmin = $state(false);

	function openCreateAdmin(t: Tenant): void {
		adminTarget = t;
		adminUsername = '';
		adminFullName = '';
		adminPassword = '';
	}

	async function handleCreateAdmin(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!adminTarget) return;
		if (!adminUsername.trim() || adminPassword.length < 8) {
			toastState.error('Nama pengguna wajib diisi dan kata sandi minimal 8 karakter.');
			return;
		}
		creatingAdmin = true;
		try {
			await apiRequest(`/tenants/${adminTarget.id}/admin`, {
				method: 'POST',
				body: {
					username: adminUsername.trim(),
					full_name: adminFullName.trim(),
					password: adminPassword
				}
			});
			toastState.success(`Akun admin "${adminUsername.trim()}" untuk ${adminTarget.name} berhasil dibuat.`);
			adminTarget = null;
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal membuat akun admin untuk sekolah.'));
		} finally {
			creatingAdmin = false;
		}
	}

	async function loadTenants(): Promise<void> {
		loading = true;
		loadError = '';
		try {
			const res = await apiRequest<Tenant[]>('/tenants');
			tenants = Array.isArray(res.data) ? res.data : [];
		} catch (err: unknown) {
			loadError = getErrorMessage(err, 'Gagal memuat daftar sekolah.');
		} finally {
			loading = false;
		}
	}

	async function handleCreate(e: SubmitEvent): Promise<void> {
		e.preventDefault();
		if (!name.trim() || !slug.trim()) return;
		creating = true;
		try {
			await apiRequest('/tenants', {
				method: 'POST',
				body: {
					name: name.trim(),
					slug: slug.trim().toLowerCase()
				}
			});
			toastState.success(`Sekolah ${name.trim()} berhasil dibuat.`);
			name = '';
			slug = '';
			await loadTenants();
		} catch (err: unknown) {
			toastState.error(getErrorMessage(err, 'Gagal membuat sekolah baru.'));
		} finally {
			creating = false;
		}
	}

	onMount(() => {
		if (authState.role !== 'superadmin') {
			void goto('/admin', { replaceState: true });
			return;
		}
		void loadTenants();
	});
</script>

<svelte:head>
	<title>Daftar Sekolah | Aether CBT</title>
</svelte:head>

<div class="flex flex-col gap-6">
	<div>
		<h1 class="t-section text-[var(--text-primary)]">Daftar sekolah</h1>
		<p class="t-sm mt-1 text-[var(--text-muted)]">
			Data peserta, soal, dan hasil ujian tiap sekolah terpisah.
		</p>
	</div>

	<form
		onsubmit={handleCreate}
		class="grid grid-cols-1 gap-4 rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 sm:grid-cols-12 sm:items-end"
	>
		<div class="sm:col-span-5">
			<Input label="Nama sekolah" bind:value={name} placeholder="Contoh: SMA Negeri 1 Nusantara" required />
		</div>
		<div class="sm:col-span-4">
			<Input label="Subdomain" bind:value={slug} placeholder="Contoh: sman1-nusantara" required />
		</div>
		<div class="sm:col-span-3">
			<Button type="submit" variant="primary" fullWidth loading={creating}>
				<Icon name="plus" size={16} />
				<span>Tambah sekolah</span>
			</Button>
		</div>
	</form>

	<section class="overflow-hidden rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)]">
		{#if loading}
			<Spinner label="Memuat daftar sekolah..." />
		{:else if loadError}
			<LoadIssue message={loadError} retry={loadTenants} />
		{:else if tenants.length === 0}
			<EmptyState icon="building" title="Belum ada sekolah" description="Tambah sekolah pertama di atas." />
		{:else}
			<PageWindow items={tenants} unit="sekolah"
				placeholder="Cari sekolah atau subdomain"
				searchText={(row) => [row.slug, row.name].join(' ')}>
				{#snippet children(visible)}
					<table aria-label="Daftar sekolah" class="w-full border-collapse text-left">
						<thead>
							<tr class="border-b border-[var(--border-default)] bg-[var(--bg-subtle)]/50 text-[var(--text-muted)]">
								<th scope="col" class="t-sm px-5 py-2.5 font-medium">ID</th>
								<th scope="col" class="t-sm px-4 py-2.5 font-medium">Nama sekolah</th>
								<th scope="col" class="t-sm px-4 py-2.5 font-medium">Subdomain</th>
								<th scope="col" class="t-sm px-4 py-2.5 font-medium">Status</th>
								<th scope="col" class="t-sm px-5 py-2.5 text-right font-medium">Aksi</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--border-default)]">
							{#each visible as t (t.id)}
								<tr class="ui-transition hover:bg-[var(--bg-subtle)]/45">
									<td data-label="ID" class="t-dense tabular px-5 py-2.5 text-[var(--text-muted)]">{t.id}</td>
									<td data-label="Nama sekolah" class="t-dense px-4 py-2.5 font-medium text-[var(--text-primary)]">{t.name}</td>
									<td data-label="Subdomain" class="t-dense px-4 py-2.5 text-[var(--text-secondary)]">{t.slug}</td>
									<td data-label="Status" class="px-4 py-2.5">
										<StatusBadge tone={t.is_active ? 'success' : 'neutral'}>
											{t.is_active ? 'Aktif' : 'Nonaktif'}
										</StatusBadge>
									</td>
									<td class="px-5 py-2.5 text-right">
										<Button variant="secondary" size="sm" onclick={() => openCreateAdmin(t)}>
											<Icon name="plus" size={14} />
											<span>Buat admin</span>
										</Button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				{/snippet}
			</PageWindow>
		{/if}
	</section>
</div>

<Modal
	open={adminTarget !== null}
	title={adminTarget ? `Buat akun admin — ${adminTarget.name}` : 'Buat akun admin'}
	onclose={() => (adminTarget = null)}
>
	<form onsubmit={handleCreateAdmin} class="flex flex-col gap-4">
		<p class="t-sm text-[var(--text-muted)]">
			Akun admin ini hanya dapat mengelola data sekolah pada sekolah terkait.
		</p>
		<Input
			label="Nama pengguna"
			bind:value={adminUsername}
			placeholder="Contoh: admin_sman1"
			required
		/>
		<Input
			label="Nama lengkap (opsional)"
			bind:value={adminFullName}
			placeholder="Contoh: Proktor SMA Negeri 1"
		/>
		<PasswordField
			label="Kata sandi"
			bind:value={adminPassword}
			placeholder="Minimal 8 karakter"
			minlength={8}
			required
		/>
		<div class="flex items-center justify-end gap-2.5 pt-2">
			<Button type="button" variant="secondary" onclick={() => (adminTarget = null)}>Batal</Button>
			<Button type="submit" variant="primary" loading={creatingAdmin}>Buat akun admin</Button>
		</div>
	</form>
</Modal>
