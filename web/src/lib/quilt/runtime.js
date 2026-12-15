// Runtime controller wiring tooltip, hover dim, corner marks, cloth, labels,
// scene build, relayout, and viewport resize for QuiltCanvas.
import * as d3 from 'd3';
import { BASE_UNIT_DRIFT } from '../quiltTuning.js';
import { computeBaseUnit } from '../quiltSupport.js';
import { createTooltipController } from './tooltip.js';
import { createHoverDim } from './hoverDim.js';
import { createCornerMarksController } from './cornerMarks.js';
import { createClothController } from './cloth.js';
import { createLabelsController } from './labels.js';
import { buildQuiltScene, runRelayout } from './scene.js';

export function createQuiltRuntime(host) {
  let lattice = null;
  let contentG = null;
  let scrollPan = null;
  let isGestureMoved = () => false;
  let lastBuiltW = 0;
  let lastBuiltH = 0;
  let buildRetries = 0;
  let buildRetryFrame = null;

  const tooltipCtrl = createTooltipController({ getRole: host.roleMarkRole });
  let labelsCtrl;
  const cornerMarksCtrl = createCornerMarksController({
    getRole: host.roleMarkRole,
    getTransformK: () => host.getTransform().k,
    hasLabel: (id) => labelsCtrl.hasLabel(id),
  });
  const hoverDim = createHoverDim({
    getSvgSelection: host.getSvgSelection,
    getCornerMarks: () => cornerMarksCtrl.map,
  });
  const clothCtrl = createClothController({
    getContentG: () => contentG,
    getLattice: () => lattice,
    getTileMap: host.getTileMap,
    getAffinityData: host.getAffinityData,
    getTransformK: () => host.getTransform().k,
  });

  function panQuiltBy(dxScreen, dyScreen) {
    const svgSelection = host.getSvgSelection();
    const zoomBehavior = host.getZoomBehavior();
    if (!svgSelection || !zoomBehavior) return;
    const k = host.getTransform().k || 1;
    svgSelection.interrupt('zoomFit');
    zoomBehavior.translateBy(svgSelection, dxScreen / k, dyScreen / k);
  }

  function zoomQuiltBy(ratio, clientX, clientY) {
    const svgSelection = host.getSvgSelection();
    const zoomBehavior = host.getZoomBehavior();
    if (!svgSelection || !zoomBehavior) return;
    const node = svgSelection.node();
    if (!node) return;
    const rect = node.getBoundingClientRect();
    svgSelection.interrupt('zoomFit');
    zoomBehavior.scaleBy(svgSelection, ratio, [clientX - rect.left, clientY - rect.top]);
  }

  labelsCtrl = createLabelsController({
    getLabelsEl: host.getLabelsEl,
    getContainerEl: host.getContainerEl,
    getFrameSize: host.getFrameSize,
    getTransform: host.getTransform,
    getCanvasOffset: host.getCanvasOffset,
    getPlacedTiles: host.getPlacedTiles,
    getTileMap: host.getTileMap,
    getShowLabels: host.getShowLabels,
    getSelectedSlug: host.getSelectedSlug,
    getRole: host.roleMarkRole,
    getScrollPan: () => scrollPan,
    panQuiltBy,
    zoomQuiltBy,
    getOnPatchClick: host.getOnPatchClick,
    getOnPatchHover: host.getOnPatchHover,
    hoverDim,
    tooltipCtrl,
    cornerMarksCtrl,
  });

  function relayout(ids) {
    runRelayout({
      ids,
      treeData: host.getTreeData(),
      affinityData: host.getAffinityData(),
      groupsMeta: host.getGroupsMeta(),
      tileMap: host.getTileMap(),
      baseUnit: host.getBaseUnit(),
      insetRight: host.getInsetRight(),
      insetTop: host.getInsetTop(),
      contentG,
      svgSelection: host.getSvgSelection(),
      zoomBehavior: host.getZoomBehavior(),
      labelsEl: host.getLabelsEl(),
      wantsOpenSquare: host.wantsOpenSquare,
      isGestureMoved,
      onOpenSquareClick: host.getOnOpenSquareClick(),
      getContainerSize: host.getContainerSize,
      setLattice: (l) => { lattice = l; },
      setCanvasOffset: host.setCanvasOffset,
      setPlacedTiles: host.setPlacedTiles,
      clothCtrl,
      labelsCtrl,
    });
  }

  function buildLayout() {
    const containerEl = host.getContainerEl();
    const treeData = host.getTreeData();
    if (!containerEl || !treeData?.children?.length) return;

    const { vw, vh } = host.getContainerSize();
    if (!vw || !vh) {
      if (buildRetryFrame === null && buildRetries < 60) {
        buildRetries++;
        buildRetryFrame = requestAnimationFrame(() => {
          buildRetryFrame = null;
          if (!host.getLayoutBuilt()) buildLayout();
        });
      }
      return;
    }
    buildRetries = 0;

    host.setLayoutBuilt(true);
    const animate = host.consumeFirstBuild();
    lastBuiltW = vw;
    lastBuiltH = vh;
    host.setTransform(d3.zoomIdentity);
    const labelsEl = host.getLabelsEl();
    if (labelsEl) labelsEl.style.opacity = '0';
    host.setTileMap(new Map());

    const scene = buildQuiltScene({
      containerEl,
      labelsEl,
      vw,
      vh,
      treeData,
      affinityData: host.getAffinityData(),
      groupsMeta: host.getGroupsMeta(),
      insetRight: host.getInsetRight(),
      insetTop: host.getInsetTop(),
      interactive: host.getInteractive(),
      animate,
      wantsOpenSquare: host.wantsOpenSquare,
      existingScrollPan: scrollPan,
      clothCtrl,
      cornerMarksCtrl,
      hoverDim,
      tooltipCtrl,
      labelsCtrl,
      onPatchHover: host.getOnPatchHover(),
      onPatchClick: host.getOnPatchClick(),
      onBackgroundClick: host.getOnBackgroundClick(),
      onOpenSquareClick: host.getOnOpenSquareClick(),
      onZoomEvent: host.onZoomEvent,
      getTransform: host.getTransform,
      setTransform: host.setTransform,
      setLattice: (l) => { lattice = l; },
      setBaseUnit: host.setBaseUnit,
      setCanvasOffset: host.setCanvasOffset,
      setPlacedTiles: host.setPlacedTiles,
      setTileMap: host.setTileMap,
    });

    contentG = scene.contentG;
    host.setSvgSelection(scene.svgSelection);
    host.setZoomBehavior(scene.zoomBehavior);
    scrollPan = scene.scrollPan;
    isGestureMoved = scene.isGestureMoved;

    const standingIds = host.getVisibleIds();
    if (standingIds.size !== treeData.children.length) {
      relayout(standingIds);
    }
  }

  function resizeViewport(vw, vh) {
    const dx = (vw - lastBuiltW) / 2;
    const dy = (vh - lastBuiltH) / 2;
    lastBuiltW = vw;
    lastBuiltH = vh;
    const svgSelection = host.getSvgSelection();
    const zoomBehavior = host.getZoomBehavior();
    svgSelection.attr('width', vw).attr('height', vh);
    const t = host.getTransform();
    svgSelection.call(
      zoomBehavior.transform,
      d3.zoomIdentity.translate(t.x + dx, t.y + dy).scale(t.k),
    );
  }

  function handleResize() {
    host.clearFrameSize();
    const treeData = host.getTreeData();
    if (!treeData?.children?.length) return;
    const { vw, vh } = host.getContainerSize();
    if (!vw || !vh) return;
    const typeMoved = labelsCtrl.syncBadgeType();
    if (!typeMoved && Math.abs(vw - lastBuiltW) < 2 && Math.abs(vh - lastBuiltH) < 2) return;
    if (typeMoved) { labelsCtrl.dropAllLabels(); labelsCtrl.updateLabels(); }

    const baseUnit = host.getBaseUnit();
    const idealUnit = computeBaseUnit(vw, vh, treeData.children.length, host.getInsetRight());
    if (host.getSvgSelection() && host.getZoomBehavior() &&
        Math.abs(idealUnit - baseUnit) <= baseUnit * BASE_UNIT_DRIFT) {
      resizeViewport(vw, vh);
      return;
    }
    host.setLayoutBuilt(false);
    host.setTileMap(new Map());
    buildLayout();
  }

  function cancelBuildRetry() {
    if (buildRetryFrame !== null) {
      cancelAnimationFrame(buildRetryFrame);
      buildRetryFrame = null;
    }
  }

  function onFontsReady() {
    labelsCtrl.resetBadgeType();
    labelsCtrl.dropAllLabels();
    labelsCtrl.updateLabels();
  }

  function destroy() {
    cancelBuildRetry();
    tooltipCtrl.destroy();
    labelsCtrl.destroy();
    hoverDim.resetDim();
    clothCtrl.destroy();
  }

  return {
    tooltipCtrl,
    hoverDim,
    cornerMarksCtrl,
    clothCtrl,
    labelsCtrl,
    buildLayout,
    relayout,
    handleResize,
    cancelBuildRetry,
    onFontsReady,
    destroy,
  };
}
