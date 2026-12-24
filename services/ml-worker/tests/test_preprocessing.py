"""Check online imputation against the original column-wise operation."""
from types import SimpleNamespace

import numpy as np
import pandas as pd
import pytest

from app.features.preprocessing import Preprocessor


@pytest.mark.parametrize("rows", [1, 2])
@pytest.mark.parametrize("category", [None, "existing"])
def test_imputation_matches_column_fill(rows, category):
    imputer = SimpleNamespace(
        transformers_=[("num", None, ["amt", "absent"]), ("cat", None, ["kind"])],
        named_transformers_={
            "num": SimpleNamespace(statistics_=[1.25, 0.0]),
            "cat": SimpleNamespace(statistics_=["fallback"]),
        },
    )
    stage = Preprocessor(SimpleNamespace(imputer=imputer))
    frame = pd.DataFrame(
        {"kind": [category] * rows, "amt": [np.nan] * rows,
         "untouched": [np.nan] * rows, "zero": [0.0] * rows},
        index=range(4, 4 + rows),
    )
    expected = frame.fillna({"amt": 1.25, "absent": 0.0, "kind": "fallback"})
    pd.testing.assert_frame_equal(stage.transform(frame), expected)
