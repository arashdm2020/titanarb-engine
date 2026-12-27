// SPDX-License-Identifier: BUSL-1.1
pragma solidity =0.7.6;
pragma abicoder v2;

import 'contracts/libraries/DataStorage.sol';

// Executes the unmodified upstream library. Each call resets the slots it uses.
contract ObservationReference {
    using DataStorage for DataStorage.Timepoint[65536];
    DataStorage.Timepoint[65536] private points;

    // Seed only the slots read by this short-window wrap case. Other slots
    // are not accessed by DataStorage in this case.
    function wrap() external returns (bytes32) {
        uint16[4] memory slots = [uint16(0), 1, 65534, 65535];
        for (uint256 i = 0; i < slots.length; i++) {
            uint16 slot = slots[i];
            points[slot] = DataStorage.Timepoint(true, uint32(slot) + 1,
                int56(uint56(slot) * 3), 0, 0, 3, 0);
        }
        uint16 index = points.write(65535, 65537, 3, 7, 9);
        (uint88 vol, uint256 volume) = points.getAverages(65537, 3, index, 7);
        return keccak256(abi.encode(bytes32(0), index, points[index], vol, volume));
    }

    function run(uint32 initialTime, int24 initialTick, uint32[8] calldata times,
        int24[8] calldata ticks, uint128[8] calldata liquidity, uint128[8] calldata volumes)
        external returns (bytes32 digest)
    {
        for (uint16 j = 0; j < 9; j++) delete points[j];
        points.initialize(initialTime, initialTick);
        uint16 index;
        for (uint256 i = 0; i < 8; i++) {
            index = points.write(index, times[i], ticks[i], liquidity[i], volumes[i]);
            (uint88 vol, uint256 volume) = points.getAverages(times[i], ticks[i], index, liquidity[i]);
            digest = keccak256(abi.encode(digest, index, points[index], vol, volume));
        }
    }
}
