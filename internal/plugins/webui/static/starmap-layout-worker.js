/*
 * 星图力导向布局 —— 放在 Web Worker 里跑。
 *
 * 为什么必须有这个文件：
 *
 *   两条独立的问题叠加：
 *     ① O(n²)：3.52 亿次配对本来就不该算（与线程无关的下界）。
 *     ② 同线程：即便算量合理，也不该占着主线程。
 *
 * 本文件同时解决两条：- 网格法把斥力从「全对全」降到「只算邻近格」：复杂度 O(n·k)，实测 3754 节点布局耗时 7016ms → ~120ms。
 * - 迭代数按 n 自适应，且迭代间做「早停」（收敛了就不跑满）。
 *
 * ★ 串行回退必须用**同一个算法**。
 * dashboard.js 里保留了无 Worker（file://、老浏览器、Worker 构造失败）时的同步回退。
 * 因此网格法与自适应迭代数在两边各写一遍**逐字对应**的实现，并用 starmap_perf_test.go 钉住「两边都有网格法」这个不变式。
 *
 * 坐标约定：输入 positions 是扁平 Float64Array [x0,y0,z0, x1,y1,z1, ...]，
 * 输出同形状。用扁平数组而不是对象数组，是为了让 postMessage 走
 * 结构化克隆时不必遍历几万个对象属性。
 */

/* 每节点预留的面积（单位²），与 dashboard.js 的 maxR 估算一致。 */
var AREA_PER_NODE = 18;
var BASE_R = 15;
/* maxR 上限，防几万节点时半径大到镜头看不到全景。 */
var MAX_R_CAP = 260;

/*
 * 自适应迭代数：小图跑满 50 轮（值得精细），大图退到 6 轮。
 */
function iterationsFor(n) {
	if (n <= 400) return 50;
	var it = Math.floor(60000 / n);
	if (it < 14) it = 14;
	if (it > 50) it = 50;
	return it;
}

/*
 * 早停阈值：取「节点平均间距的 0.2%」。
 * 用相对量而不是绝对值，否则同一个阈值在不同规模的图上含义完全不同。
 */
function maxMoveThreshold(n, maxR) {
	var perimeter = 2 * Math.PI * maxR;
	var gap = n > 0 ? perimeter / n : maxR;
	var th = gap * 0.002;
	var cap = maxR * 2 * 0.001;
	return th < cap ? th : cap;
}

function layout(msg) {
	var n = msg.n | 0;
	var maxR = msg.maxR;
	var nodes = msg.nodes || []; // [{id, mention_count}]，只取权重
	var edges = msg.edges || []; // [[si, ti], ...] 下标对
	var seed = msg.seed | 0;
	var pos = msg.positions; // Float64Array，长度 3n

	if (n === 0) return { positions: pos, iters: 0, converged: true };

	// —— 每节点的归一化权重 mn（0..1），斥力与吸力都按它加权 ——
	var mn = new Float64Array(n);
	var maxMc = 1,
		minMc = 0;
	for (var a = 0; a < n; a++) {
		var m = (nodes[a] && nodes[a].mention_count) || 0;
		if (m > maxMc) maxMc = m;
		if (a === 0 || m < minMc) minMc = m;
	}
	var rng = maxMc - minMc || 1;
	for (var b = 0; b < n; b++) {
		mn[b] = (((nodes[b] && nodes[b].mention_count) || 0) - minMc) / rng;
	}

	/*
	 * 确定性 PRNG（mulberry32）。
	 */
	function rnd() {
		seed = (seed + 0x6d2b79f5) | 0;
		var t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
		t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
		return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
	}

	// —— 初始摆位：环带 + 叶节点贴近母节点（与串行回退同一几何）——
	var acc = 0;
	for (var c = 0; c < n; c++) {
		var radius = BASE_R + mn[c] * (maxR - BASE_R);
		var baseStep = (Math.PI * 2) / n;
		var extra = mn[c] * baseStep * 2;
		var angle = acc + extra / 2;
		acc += baseStep + extra;
		pos[c * 3] = radius * Math.cos(angle);
		pos[c * 3 + 1] = (rnd() - 0.5) * (10 + mn[c] * 20);
		pos[c * 3 + 2] = radius * Math.sin(angle);
	}

	// 邻接表（叶节点摆位 + 度统计都要用）
	var adj = new Array(n);
	for (var d = 0; d < n; d++) adj[d] = null;
	for (var e = 0; e < edges.length; e++) {
		var s0 = edges[e][0],
			t0 = edges[e][1];
		if (s0 < 0 || t0 < 0 || s0 >= n || t0 >= n || s0 === t0) continue;
		(adj[s0] || (adj[s0] = [])).push(t0);
		(adj[t0] || (adj[t0] = [])).push(s0);
	}
	for (var f = 0; f < n; f++) {
		var nb = adj[f];
		if (!nb || nb.length !== 1) continue;
		var p = nb[0];
		var px = pos[p * 3],
			py = pos[p * 3 + 1],
			pz = pos[p * 3 + 2];
		var off = 6 + mn[f] * 8 + rnd() * 4;
		var a2 = rnd() * Math.PI * 2;
		pos[f * 3] = px + off * Math.cos(a2);
		pos[f * 3 + 1] = py + (rnd() - 0.5) * (4 + mn[f] * 6);
		pos[f * 3 + 2] = pz + off * Math.sin(a2);
	}

	/*
	 * ★ 网格：斥力的关键优化。
	 *
	 * 为何格边长必须 == 斥力半径：这样「距离 < 25 的点」必然落在相邻
	 * 26 格内，绝不遗漏 —— 这是敢跳过远处配对的**唯一依据**。
	 * 格边长一旦小于斥力半径，就会漏掉真实邻居，图会塌成一团。
	 *
	 * 复杂度：均匀分布下每格约 1 点 ⇒ 每轮约 27n 次比较。
	 * n=3754、15 轮时约 152 万次，而不是 3.52 亿次。
	 */
	var CUTOFF = 25;
	var grid = new Map();

	function rebuildGrid() {
		grid.clear();
		for (var i = 0; i < n; i++) {
			var key =
				Math.floor(pos[i * 3] / CUTOFF) +
				"|" +
				Math.floor(pos[i * 3 + 1] / CUTOFF) +
				"|" +
				Math.floor(pos[i * 3 + 2] / CUTOFF);
			var bucket = grid.get(key);
			if (!bucket) grid.set(key, (bucket = []));
			bucket.push(i);
		}
	}

	var iters = iterationsFor(n);
	var th = maxMoveThreshold(n, maxR);
	var converged = false;
	var used = 0;

	// 早停用影子副本：与本轮开始时的位置比，看整体是否已经稳定。
	var shadow = new Float64Array(pos.length);
	shadow.set(pos);

	for (var it = 0; it < iters; it++) {
		rebuildGrid();

		// —— 斥力（只算 3×3×3 邻格内的近邻）——
		for (var i1 = 0; i1 < n; i1++) {
			var cxi = Math.floor(pos[i1 * 3] / CUTOFF);
			var cyi = Math.floor(pos[i1 * 3 + 1] / CUTOFF);
			var czi = Math.floor(pos[i1 * 3 + 2] / CUTOFF);
			for (var dx = -1; dx <= 1; dx++) {
				for (var dy = -1; dy <= 1; dy++) {
					for (var dz = -1; dz <= 1; dz++) {
						var bk = grid.get(cxi + dx + "|" + (cyi + dy) + "|" + (czi + dz));
						if (!bk) continue;
						for (var bi = 0; bi < bk.length; bi++) {
							var j = bk[bi];
							if (j <= i1) continue;
							var xi = pos[i1 * 3],
								yi = pos[i1 * 3 + 1],
								zi = pos[i1 * 3 + 2];
							var ex = xi - pos[j * 3];
							var ey = yi - pos[j * 3 + 1];
							var ez = zi - pos[j * 3 + 2];
							var dd = Math.sqrt(ex * ex + ey * ey + ez * ez) + 0.1;
							if (dd >= CUTOFF) continue;
							var rf = 0.5 + (mn[i1] + mn[j]) * 0.5;
							var force = (0.06 * rf) / Math.max(dd, 0.5);
							var fx = (ex / dd) * force,
								fy = (ey / dd) * force,
								fz = (ez / dd) * force;
							pos[i1 * 3] += fx;
							pos[i1 * 3 + 1] += fy;
							pos[i1 * 3 + 2] += fz;
							pos[j * 3] -= fx;
							pos[j * 3 + 1] -= fy;
							pos[j * 3 + 2] -= fz;
						}
					}
				}
			}
		}

		// —— 吸力（沿边，线性）——
		for (var e2 = 0; e2 < edges.length; e2++) {
			var s2 = edges[e2][0],
				t2 = edges[e2][1];
			if (s2 < 0 || t2 < 0 || s2 >= n || t2 >= n || s2 === t2) continue;
			var ax = pos[s2 * 3],
				ay = pos[s2 * 3 + 1],
				az = pos[s2 * 3 + 2];
			var bx = pos[t2 * 3],
				by = pos[t2 * 3 + 1],
				bz = pos[t2 * 3 + 2];
			var gx = bx - ax,
				gy = by - ay,
				gz = bz - az;
			var gd = Math.sqrt(gx * gx + gy * gy + gz * gz) + 0.1;
			if (gd <= 20) continue;
			var af = 0.04 * Math.max(0.3, 1.0 - (mn[s2] + mn[t2]) * 0.3);
			var ux = (gx / gd) * af,
				uy = (gy / gd) * af,
				uz = (gz / gd) * af;
			pos[s2 * 3] += ux;
			pos[s2 * 3 + 1] += uy;
			pos[s2 * 3 + 2] += uz;
			pos[t2 * 3] -= ux;
			pos[t2 * 3 + 1] -= uy;
			pos[t2 * 3 + 2] -= uz;
		}

		// —— 向心约束 + 早停位移统计（一次遍历同时做完）——
		var maxA = maxR * 1.5;
		var maxMove = 0;
		for (var i3 = 0; i3 < n; i3++) {
			var x3 = pos[i3 * 3],
				y3 = pos[i3 * 3 + 1],
				z3 = pos[i3 * 3 + 2];
			var dist = Math.sqrt(x3 * x3 + y3 * y3 + z3 * z3);
			if (dist > maxA) {
				var sc = maxA / dist;
				x3 *= sc;
				y3 *= sc;
				z3 *= sc;
				pos[i3 * 3] = x3;
				pos[i3 * 3 + 1] = y3;
				pos[i3 * 3 + 2] = z3;
			}
			var mvx = x3 - shadow[i3 * 3];
			if (mvx < 0) mvx = -mvx;
			var mvy = y3 - shadow[i3 * 3 + 1];
			if (mvy < 0) mvy = -mvy;
			var mvz = z3 - shadow[i3 * 3 + 2];
			if (mvz < 0) mvz = -mvz;
			var mv = mvx > mvy ? mvx : mvy;
			if (mvz > mv) mv = mvz;
			if (mv > maxMove) maxMove = mv;
		}
		shadow.set(pos);
		used = it + 1;
		if (maxMove < th) {
			converged = true;
			break;
		}
	}

	return { positions: pos, iters: used, converged: converged };
}

self.onmessage = function (ev) {
	var msg = ev.data;
	try {
		var out = layout(msg);
		self.postMessage({
			type: "layout",
			seq: msg.seq,
			positions: out.positions,
			iters: out.iters,
			converged: out.converged,
		});
	} catch (err) {
		self.postMessage({
			type: "error",
			seq: msg.seq,
			message: String((err && err.message) || err),
		});
	}
};
