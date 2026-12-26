import { startDialogs } from "./dialog";
import { startDrag } from "./drag";
import { startFind } from "./find";
import { startFlash } from "./flash";
import { startForms } from "./forms";
import { startNow } from "./grid";
import { startKeys } from "./keys";
import { startLive } from "./live";
import { startPicker } from "./picker";
import { startPush } from "./push";
import { startQuick } from "./quick";

startFlash();
startKeys(); // before dialogs: a tick inside a link must not open the link
startDrag();
startDialogs();
startForms();
startPicker();
startQuick();
startFind();
startNow();
startLive();
startPush();
