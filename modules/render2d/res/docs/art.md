---
id: render2d/art
search_names: [Aseprite, pixel art, drawing, layers, undo, redo]
icon: file.art
group: asset-studio
group_title: Assets and Art Studio
group_order: 15
group_icon: file.art
order: 5
title: Art Studio: drawing, frames and source files
summary: Create a drawing, edit layers and frames, then distinguish saving its source from publishing game assets.
---
# Art Studio: drawing, frames and source files

Art Studio edits source documents; the asset pipeline prepares the sprite frames and animation clips used by the game. Start with a new drawing to learn the canvas without changing a shared imported image.

## Version and availability

This is the development-branch guide, not a claim that the public 0.12.1 download contains every Stage 12.5 change. Desktop Art uses the project's open document and Undo. Standalone web Studio uses a browser-local document and explicit file exchange; it does not automatically edit a desktop project's dirty document. An embedded Try scene demonstrates runtime behaviour, not the full authoring workspace.

| Workflow | Documented state |
|---|---|
| Editable `.aeart`, layers, frames and channels | Existing source workflow; save the source before importing/publishing its generated game assets. |
| Open a PNG directly for drawing | Development implementation opens an in-memory draft; first Save asks to create/link `.aeart`, not silently overwrite PNG. Final UI/save/recovery acceptance is pending. |
| Real `.ase` / `.aseprite` input | Subset importer into a new `.aeart`, with diagnostics and confirmation for omitted data. |
| `.aseprite` output | Development interchange-copy export, not the normal Save format or verified lossless round trip. Keep the Aego source and stable game references. |
| Drawing from a tablet over LAN | Remote Art Studio connects to the open desktop document. |

## Drawing from a tablet

Open your drawing on the desktop and open **Remote Art Studio**. Enter the computer’s LAN address and port (default 17854). For HTTPS, choose a certificate trusted by the tablet for that address and its matching private key file. To use HTTP on a trusted LAN, explicitly select the unencrypted option. Start the server and scan the QR code. The one-time link expires after three minutes. Use **New QR** for another device or an expired link.

Approve the device on the desktop. Enable drawing and saving to disk separately. **Follow desktop** tracks the active drawing. Select a document tab to pin it. Draw a stroke, undo it on the desktop, then redo it on the tablet. Remote Save writes the open source through the desktop editor. Resolve recovery or choose a destination for a new drawing on the desktop.

Switching desktop tabs during a stroke keeps the remaining points on the original drawing. Closing and reopening that file starts a new editing session. Select the reopened tab before drawing again. If the connection drops after the desktop commits a stroke, Undo or Save, the tablet retries with the original command ID and the desktop acknowledges the existing change.

## First drawing

Input: a writable desktop project and a new, unused source path. Choose **Assets → New Pixel Art**, create a 32×32 `.aeart`, and open it from Assets. Select Pencil, choose a colour and draw a short stroke. Undo should remove that stroke; Redo should restore it. Save the document, close it and reopen the same source to check the pixels.

Layers organize pixels within a drawing; they are not scene render-order layers or physics collision layers. Select a layer before drawing. A locked or reference layer is not an ordinary writable paint target. Changing the active frame or surface channel changes the target cel, not the source AssetID.

## Frames and preview

In Animation Timeline, duplicate the current frame, select the second frame and change its pixels. Enable Onion Skin to compare adjacent frames. Set a different frame duration and play the preview: the timing should follow the document's durations. A linked cel shares content with its linked target; unlink before making an independent variant. Saving the drawing and assigning a generated clip to an AnimationPlayer are separate actions.

Check: reopen the source, select both frames and compare their pixels and durations. Then import/publish the saved source and explicitly assign the prepared frame or clip in the game. Particle flipbooks use their configured FPS, not every authored frame duration or tag.

## Save, publish and conflicts

Save writes the editable source. Import prepares runtime artifacts. Assigning a prepared frame or animation changes a scene or preset reference; exporting packages saved project inputs. None of these is a SaveGame operation. Keep `.meta` with the source so AssetIDs remain stable.

Opening a PNG draft alone must not write files. Its development first-Save route creates a linked `.aeart` after confirmation and warns that shared users are affected; the original PNG is not the save target. If an external edit, unresolved recovery or import-journal guard blocks the operation, keep the dirty document open and resolve that specific conflict. Do not delete recovery or force a blanket reimport to dismiss it.

## Legacy copy workflows

Choose **Assets → New Pixel Art** to create an editable `.aeart` source. Open it from Assets to edit the canvas and asset timeline. Prepared sprite frames and animation clips are generated by the existing asset pipeline; a source document is not a replacement for an exported runtime asset.

In Image Viewer, **Edit as .aeart copy** copies the entire PNG as a single frame. For a PNG with multiple saved, equally sized slices, **Create animation from PNG slices** instead creates an independent `.aeart` with one frame per saved slice, in metadata order, and a duration you choose for all frames. The confirmation lists what is not transferred: names and IDs, pivots, surface channels, materials and existing animation clips. The original PNG, its metadata, existing animations and scene references are not changed. Assign the new sprite frames or generated clip explicitly; this is not direct PNG editing.

## Import an Aseprite file

Choose **Assets → Import Aseprite**, enter the `.ase` or `.aseprite` file path and a new `.aeart` path in the project, and select **Import**. A relative input path starts at the project root. The original file is not changed. The destination must not already exist. The imported source opens in Art Studio; its frames and tags produce prepared sprite and animation subassets through the normal pipeline.

The supported subset includes raster, group and reference layers; RGBA, grayscale and indexed pixels; static palettes; raw, compressed and linked cels; frame durations; forward, reverse and ping-pong tags; and basic slices and pivots. Indexed transparency is normalized to palette entry zero. Normal, multiply, screen and additive layer blends are supported.

This is not a lossless importer for every Aseprite file. Tile sets and tilemaps, indexed background layers, custom ICC or gamma profiles, animated palettes, nonzero cel z-index, and unsupported blend modes are rejected. Some non-pixel metadata, finite tag repeat counts, layer UUIDs and nine-patch centers cannot be retained. When such data is omitted, the import displays diagnostics and asks for confirmation before creating the new source; cancel leaves the project unchanged. Fully transparent pixels may lose invisible RGB values in a composed preview. Keep the original file if you need unsupported information.
