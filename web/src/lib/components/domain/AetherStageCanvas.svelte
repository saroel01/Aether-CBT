<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { themeState } from '#lib/stores/theme.svelte.js';
	import { prefersReducedMotion } from '#lib/utils/platform.js';

	let containerEl = $state<HTMLDivElement | null>(null);
	let webglReady = $state(false);

	// Mutable theme refs read inside the Three.js loop without recreating the scene.
	let targetColors = {
		bg: 0xf4f6f8,
		wire: 0x0b5d6b,
		wireOpacity: 0.16,
		ring: 0x0b5d6b,
		ringOpacity: 0.22,
		accent: 0x168092
	};

	let applyThemeFn: (() => void) | null = null;
	let cleanupFn: (() => void) | null = null;

	function computeThemePalette(mode: 'light' | 'dark'): typeof targetColors {
		if (mode === 'dark') {
			return {
				bg: 0x0d1014,
				wire: 0x43bdd2,
				wireOpacity: 0.18,
				ring: 0x43bdd2,
				ringOpacity: 0.28,
				accent: 0x62cce0
			};
		}
		return {
			bg: 0xf4f6f8,
			wire: 0x0b5d6b,
			wireOpacity: 0.14,
			ring: 0x0b5d6b,
			ringOpacity: 0.22,
			accent: 0x0e7485
		};
	}

	$effect(() => {
		targetColors = computeThemePalette(themeState.resolved);
		applyThemeFn?.();
	});

	onMount(() => {
		const container = containerEl;
		if (!container) return;

		let disposed = false;

		void (async () => {
			try {
				const THREE = await import('three');
				if (disposed || !container) return;

				const width = container.clientWidth || window.innerWidth;
				const height = container.clientHeight || window.innerHeight;

				const scene = new THREE.Scene();
				const palette = computeThemePalette(themeState.resolved);
				scene.fog = new THREE.FogExp2(palette.bg, 0.068);

				const camera = new THREE.PerspectiveCamera(42, width / height, 0.1, 100);
				camera.position.set(0, 2.2, 10.5);
				camera.lookAt(0, 0, 0);

				const renderer = new THREE.WebGLRenderer({
					antialias: true,
					alpha: true,
					powerPreference: 'low-power'
				});
				renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
				renderer.setSize(width, height);
				renderer.setClearColor(0x000000, 0);
				container.appendChild(renderer.domElement);

				// Sculpted architectural topographic wave surface
				const planeGeo = new THREE.PlaneGeometry(28, 18, 68, 42);
				const initialPosAttr = planeGeo.attributes.position;
				if (!initialPosAttr) {
					planeGeo.dispose();
					renderer.dispose();
					return;
				}
				const basePositions = new Float32Array(initialPosAttr.array);
				const wireMat = new THREE.MeshBasicMaterial({
					color: palette.wire,
					wireframe: true,
					transparent: true,
					opacity: palette.wireOpacity
				});
				const waveMesh = new THREE.Mesh(planeGeo, wireMat);
				waveMesh.rotation.x = -Math.PI * 0.42;
				waveMesh.position.set(0, -2.4, -1.5);
				scene.add(waveMesh);

				// Subtle precision architectural orbital rings floating in depth
				const ringGroup = new THREE.Group();
				const ringGeo1 = new THREE.TorusGeometry(4.4, 0.012, 12, 96);
				const ringMat1 = new THREE.MeshBasicMaterial({
					color: palette.ring,
					transparent: true,
					opacity: palette.ringOpacity
				});
				const ring1 = new THREE.Mesh(ringGeo1, ringMat1);
				ring1.rotation.set(Math.PI * 0.36, Math.PI * 0.14, 0);
				ringGroup.add(ring1);

				const ringGeo2 = new THREE.TorusGeometry(5.8, 0.008, 12, 112);
				const ringMat2 = new THREE.MeshBasicMaterial({
					color: palette.accent,
					transparent: true,
					opacity: palette.ringOpacity * 0.65
				});
				const ring2 = new THREE.Mesh(ringGeo2, ringMat2);
				ring2.rotation.set(-Math.PI * 0.28, -Math.PI * 0.2, Math.PI * 0.1);
				ringGroup.add(ring2);

				ringGroup.position.set(0, 0.4, -3.5);
				scene.add(ringGroup);

				applyThemeFn = () => {
					if (scene.fog instanceof THREE.FogExp2) {
						scene.fog.color.setHex(targetColors.bg);
					}
					wireMat.color.setHex(targetColors.wire);
					wireMat.opacity = targetColors.wireOpacity;
					ringMat1.color.setHex(targetColors.ring);
					ringMat1.opacity = targetColors.ringOpacity;
					ringMat2.color.setHex(targetColors.accent);
					ringMat2.opacity = targetColors.ringOpacity * 0.65;
					renderer.render(scene, camera);
				};

				let pointerX = 0;
				let pointerY = 0;
				let smoothX = 0;
				let smoothY = 0;

				const onPointerMove = (e: PointerEvent) => {
					pointerX = (e.clientX / window.innerWidth - 0.5) * 2;
					pointerY = (e.clientY / window.innerHeight - 0.5) * 2;
				};

				const onResize = () => {
					if (!container) return;
					const w = container.clientWidth || window.innerWidth;
					const h = container.clientHeight || window.innerHeight;
					camera.aspect = w / h;
					camera.updateProjectionMatrix();
					renderer.setSize(w, h);
					renderer.render(scene, camera);
				};

				window.addEventListener('pointermove', onPointerMove, { passive: true });
				window.addEventListener('resize', onResize, { passive: true });

				const reduced = prefersReducedMotion();
				let rafId = 0;
				const start = performance.now();

				const animateWave = (t: number) => {
					const posAttr = planeGeo.attributes.position;
					if (!posAttr) return;
					for (let i = 0; i < posAttr.count; i++) {
						const bx = basePositions[i * 3] ?? 0;
						const by = basePositions[i * 3 + 1] ?? 0;
						const z =
							Math.sin(bx * 0.38 + t * 0.55) * 0.52 +
							Math.cos(by * 0.46 + t * 0.42) * 0.42 +
							Math.sin((bx + by) * 0.22 - t * 0.3) * 0.25;
						posAttr.setZ(i, z);
					}
					posAttr.needsUpdate = true;
				};

				const renderFrame = (now: number) => {
					if (disposed) return;
					if (!document.hidden) {
						const t = (now - start) * 0.001;
						animateWave(t);
						smoothX += (pointerX - smoothX) * 0.04;
						smoothY += (pointerY - smoothY) * 0.04;

						camera.position.x = smoothX * 0.75;
						camera.position.y = 2.2 - smoothY * 0.45;
						camera.lookAt(0, -0.2, 0);

						ring1.rotation.z = t * 0.06;
						ring2.rotation.z = -t * 0.045;
						renderer.render(scene, camera);
					}
					rafId = requestAnimationFrame(renderFrame);
				};

				// Always draw initial static sculpted frame immediately.
				animateWave(0);
				renderer.render(scene, camera);
				webglReady = true;

				if (!reduced) {
					rafId = requestAnimationFrame(renderFrame);
				}

				cleanupFn = () => {
					disposed = true;
					if (rafId) cancelAnimationFrame(rafId);
					window.removeEventListener('pointermove', onPointerMove);
					window.removeEventListener('resize', onResize);
					planeGeo.dispose();
					wireMat.dispose();
					ringGeo1.dispose();
					ringMat1.dispose();
					ringGeo2.dispose();
					ringMat2.dispose();
					renderer.dispose();
					if (renderer.domElement.parentNode === container) {
						container.removeChild(renderer.domElement);
					}
				};
			} catch {
				// Graceful CSS atmospheric fallback if WebGL is unavailable.
				webglReady = false;
			}
		})();

		return () => {
			disposed = true;
			cleanupFn?.();
		};
	});

	onDestroy(() => {
		cleanupFn?.();
	});
</script>

<div
	aria-hidden="true"
	class="pointer-events-none fixed inset-0 z-0 overflow-hidden bg-[var(--bg-canvas)]"
>
	<!-- Subtle atmospheric radial light-field that harmonizes with Three.js & serves as graceful fallback -->
	<div
		class="absolute inset-0"
		style="background: radial-gradient(ellipse 75% 55% at 50% 0%, var(--stage-glow), transparent 72%);"
	></div>
	<div
		bind:this={containerEl}
		class="ui-transition absolute inset-0 {webglReady ? 'opacity-100' : 'opacity-0'}"
	></div>
</div>
