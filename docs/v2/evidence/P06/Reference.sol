// SPDX-License-Identifier: GPL-2.0-or-later
pragma solidity =0.7.6;

import "package/contracts/libraries/SwapMath.sol";
import "package/contracts/libraries/TickMath.sol";

contract Reference {
    function step(uint160 price, uint160 target, uint128 liquidity, int256 remaining, uint24 fee)
        external pure returns (uint160, uint256, uint256, uint256)
    {
        return SwapMath.computeSwapStep(price, target, liquidity, remaining, fee);
    }

    function ratio(int24 tick) external pure returns (uint160) {
        return TickMath.getSqrtRatioAtTick(tick);
    }
}
